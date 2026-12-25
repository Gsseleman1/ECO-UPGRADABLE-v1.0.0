package sites

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

const (
	MaxBundleFiles      = 500
	MaxBundleTotalBytes = 50 * 1024 * 1024
	MaxSingleAssetBytes = 25 * 1024 * 1024
	MaxInlineTotalBytes = 3 * 1024 * 1024
	CacheControlImmut   = "public, max-age=31536000, immutable"
	CacheControlHTML    = "public, max-age=0, must-revalidate"
	CacheControlDefault = "public, max-age=3600"
)

var (
	ErrSymlinkEscape = errors.New("symlink escapes asset root directory")
	ErrBundleLimit   = errors.New("asset bundle exceeds safety limits")
	hashedAssetRe    = regexp.MustCompile(`([-._][a-fA-F0-9]{6,}|[.-][A-Za-z0-9_-]{8,}).[a-zA-Z0-9]+$`)
)

// CollectedBundle holds metadata and optional inline bytes for a multi-file static/SPA/SSR output directory.
type CollectedBundle struct {
	Files        []domain.SiteAssetFile
	InlineAssets map[string][]byte
	FileCount    int
	TotalBytes   int64
}

// CollectAssetBundle safely walks outputDir, rejecting symlinks escaping root,
// computing SHA-256 hashes, MIME types, and optimal immutable vs HTML Cache-Control headers.
func CollectAssetBundle(outputDir string) (CollectedBundle, error) {
	if strings.TrimSpace(outputDir) == "" {
		return CollectedBundle{}, errors.New("output directory is empty")
	}
	absRoot, err := filepath.Abs(outputDir)
	if err != nil {
		return CollectedBundle{}, err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return CollectedBundle{}, err
	}
	info, err := os.Stat(realRoot)
	if err != nil {
		return CollectedBundle{}, err
	}
	if !info.IsDir() {
		return CollectedBundle{}, fmt.Errorf("%q is not a directory", outputDir)
	}

	bundle := CollectedBundle{
		Files:        make([]domain.SiteAssetFile, 0, 32),
		InlineAssets: make(map[string][]byte),
	}
	var inlineBytes int64

	walkErr := filepath.WalkDir(realRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == realRoot {
			return nil
		}
		name := d.Name()
		// Skip dotfiles/dotdirs except .well-known
		if strings.HasPrefix(name, ".") && name != ".well-known" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Symlink containment check
		if d.Type()&os.ModeSymlink != 0 {
			target, symErr := filepath.EvalSymlinks(path)
			if symErr != nil {
				return fmt.Errorf("%w: %s", ErrSymlinkEscape, name)
			}
			if !isWithinRoot(realRoot, target) {
				return fmt.Errorf("%w: %s -> %s", ErrSymlinkEscape, name, target)
			}
			st, statErr := os.Stat(target)
			if statErr != nil || st.IsDir() {
				return nil
			}
		} else if d.IsDir() {
			return nil
		}

		fi, err := os.Stat(path)
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		// Double-check resolved path containment
		if resolved, rErr := filepath.EvalSymlinks(path); rErr == nil && !isWithinRoot(realRoot, resolved) {
			return fmt.Errorf("%w: %s", ErrSymlinkEscape, name)
		}

		size := fi.Size()
		if size > MaxSingleAssetBytes {
			// Skip oversized source maps silently; reject other oversized assets
			if strings.HasSuffix(strings.ToLower(name), ".map") {
				return nil
			}
			return fmt.Errorf("%w: file %s exceeds 25 MB limit", ErrBundleLimit, name)
		}
		if bundle.FileCount+1 > MaxBundleFiles {
			return fmt.Errorf("%w: exceeds %d file limit", ErrBundleLimit, MaxBundleFiles)
		}
		if bundle.TotalBytes+size > MaxBundleTotalBytes {
			return fmt.Errorf("%w: exceeds 50 MB total limit", ErrBundleLimit)
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(realRoot, path)
		if err != nil {
			return err
		}
		urlPath := "/" + filepath.ToSlash(rel)
		sum := sha256.Sum256(raw)
		cc, imm := classifyCacheControl(urlPath)

		bundle.Files = append(bundle.Files, domain.SiteAssetFile{
			Path:         urlPath,
			SHA256:       hex.EncodeToString(sum[:]),
			SizeBytes:    int64(len(raw)),
			ContentType:  DetectContentType(urlPath),
			CacheControl: cc,
			Immutable:    imm,
		})
		bundle.FileCount++
		bundle.TotalBytes += int64(len(raw))

		if inlineBytes+int64(len(raw)) <= MaxInlineTotalBytes {
			bundle.InlineAssets[urlPath] = raw
			inlineBytes += int64(len(raw))
		}
		return nil
	})
	if walkErr != nil {
		return CollectedBundle{}, walkErr
	}

	slices.SortFunc(bundle.Files, func(a, b domain.SiteAssetFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return bundle, nil
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func classifyCacheControl(urlPath string) (string, bool) {
	lower := strings.ToLower(urlPath)
	if strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") || lower == "/sw.js" || lower == "/manifest.json" {
		return CacheControlHTML, false
	}
	if strings.HasPrefix(lower, "/assets/") ||
		strings.HasPrefix(lower, "/_next/static/") ||
		strings.HasPrefix(lower, "/_astro/") ||
		strings.HasPrefix(lower, "/static/js/") ||
		strings.HasPrefix(lower, "/static/css/") {
		return CacheControlImmut, true
	}
	base := filepath.Base(urlPath)
	if hashedAssetRe.MatchString(base) {
		return CacheControlImmut, true
	}
	return CacheControlDefault, false
}

// DetectContentType returns an accurate MIME type for static web assets.
func DetectContentType(urlPath string) string {
	switch strings.ToLower(filepath.Ext(urlPath)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs", ".cjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".webmanifest":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".txt", ".map":
		return "text/plain; charset=utf-8"
	case ".xml":
		return "application/xml; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	default:
		return "application/octet-stream"
	}
}
