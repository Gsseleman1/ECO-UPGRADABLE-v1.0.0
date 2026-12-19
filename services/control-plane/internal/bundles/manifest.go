package bundles

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const MaxBundleBytes = 25 << 20 // 25 MiB

// NormalizeTarget converts eco.json target values into canonical deployment targets.
func NormalizeTarget(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "workers", "cloudflare-workers":
		return "cloudflare-workers", nil
	case "pages", "cloudflare-pages":
		return "cloudflare-pages", nil
	default:
		return "", fmt.Errorf("invalid target %q: must be workers or pages", raw)
	}
}

// ParseAndValidateManifest decodes raw JSON bytes into EcoManifest and validates required fields.
func ParseAndValidateManifest(data []byte) (domain.EcoManifest, map[string]any, error) {
	var m domain.EcoManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, nil, fmt.Errorf("invalid eco.json: %w", err)
	}
	m.Name = strings.TrimSpace(m.Name)
	m.Target = strings.TrimSpace(m.Target)
	m.Entry = strings.TrimSpace(m.Entry)
	m.Region = strings.TrimSpace(m.Region)
	m.CompatibilityDate = strings.TrimSpace(m.CompatibilityDate)

	if m.Name == "" {
		return m, nil, errors.New("eco.json missing required field: name")
	}
	if m.Target == "" {
		return m, nil, errors.New("eco.json missing required field: target")
	}
	if _, err := NormalizeTarget(m.Target); err != nil {
		return m, nil, err
	}
	if m.Entry == "" {
		return m, nil, errors.New("eco.json missing required field: entry")
	}

	rawMap := map[string]any{}
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return m, nil, err
	}
	return m, rawMap, nil
}

// ExtractEcoJSON inspects an uploaded payload (.tar.gz, .zip, or raw JSON) and returns the eco.json bytes.
func ExtractEcoJSON(filename string, payload []byte) ([]byte, string, error) {
	if len(payload) == 0 {
		return nil, "", errors.New("uploaded bundle is empty")
	}
	if len(payload) > MaxBundleBytes {
		return nil, "", fmt.Errorf("bundle exceeds maximum allowed size (%d bytes)", MaxBundleBytes)
	}

	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return trimmed, "application/json", nil
	}

	// Gzip magic bytes 0x1f 0x8b
	if len(payload) >= 2 && payload[0] == 0x1f && payload[1] == 0x8b {
		data, err := extractFromTarGz(payload)
		return data, "application/gzip", err
	}

	// Zip magic bytes PK
	if len(payload) >= 4 && payload[0] == 'P' && payload[1] == 'K' && payload[2] == 0x03 && payload[3] == 0x04 {
		data, err := extractFromZip(payload)
		return data, "application/zip", err
	}

	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		data, err := extractFromTarGz(payload)
		return data, "application/gzip", err
	}
	if strings.HasSuffix(lower, ".zip") {
		data, err := extractFromZip(payload)
		return data, "application/zip", err
	}
	return nil, "", errors.New("unsupported bundle format: upload a .tar.gz archive, .zip archive, or eco.json file")
}

func isEcoJSONPath(name string) bool {
	clean := path.Clean(strings.ReplaceAll(strings.TrimPrefix(name, "./"), "\\", "/"))
	if strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") {
		return false
	}
	base := path.Base(clean)
	if base != "eco.json" {
		return false
	}
	// Accept root eco.json or single top-level directory <dir>/eco.json
	parts := strings.Split(clean, "/")
	return len(parts) <= 2
}

func extractFromTarGz(payload []byte) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid tar archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if isEcoJSONPath(hdr.Name) {
			data, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return nil, err
			}
			return data, nil
		}
	}
	return nil, errors.New("eco.json not found in .tar.gz archive")
}

func extractFromZip(payload []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if isEcoJSONPath(f.Name) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			data, rerr := io.ReadAll(io.LimitReader(rc, 1<<20))
			_ = rc.Close()
			if rerr != nil {
				return nil, rerr
			}
			return data, nil
		}
	}
	return nil, errors.New("eco.json not found in .zip archive")
}
