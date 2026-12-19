package bundles

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"testing"
)

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractAndValidateTarGz(t *testing.T) {
	eco := `{"name":"hello-eco-worker","target":"workers","entry":"src/index.ts","env_required":["API_GREETING"]}`
	tgz := makeTarGz(t, map[string]string{
		"hello-eco-worker/eco.json":     eco,
		"hello-eco-worker/src/index.ts": "export default { fetch() { return new Response('hi'); } }",
	})
	raw, ct, err := ExtractEcoJSON("hello.tar.gz", tgz)
	if err != nil {
		t.Fatalf("ExtractEcoJSON failed: %v", err)
	}
	if ct != "application/gzip" {
		t.Fatalf("expected application/gzip, got %s", ct)
	}
	m, _, err := ParseAndValidateManifest(raw)
	if err != nil {
		t.Fatalf("ParseAndValidateManifest failed: %v", err)
	}
	if m.Name != "hello-eco-worker" || m.Entry != "src/index.ts" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	target, err := NormalizeTarget(m.Target)
	if err != nil || target != "cloudflare-workers" {
		t.Fatalf("unexpected target: %s, err=%v", target, err)
	}
}

func TestExtractZipAndValidationErrors(t *testing.T) {
	z := makeZip(t, map[string]string{
		"eco.json": `{"name":"pages-app","target":"pages","entry":"dist/index.html"}`,
	})
	raw, ct, err := ExtractEcoJSON("pages.zip", z)
	if err != nil || ct != "application/zip" {
		t.Fatalf("zip extraction failed: ct=%s err=%v", ct, err)
	}
	m, _, err := ParseAndValidateManifest(raw)
	if err != nil || m.Name != "pages-app" {
		t.Fatalf("unexpected zip manifest: %+v err=%v", m, err)
	}

	// Missing entry should fail validation
	if _, _, err := ParseAndValidateManifest([]byte(`{"name":"bad","target":"workers"}`)); err == nil {
		t.Fatal("expected error for missing entry")
	}
	// Missing eco.json in archive should fail
	emptyTgz := makeTarGz(t, map[string]string{"src/index.ts": "console.log(1)"})
	if _, _, err := ExtractEcoJSON("empty.tar.gz", emptyTgz); err == nil {
		t.Fatal("expected error when eco.json is missing")
	}
}
