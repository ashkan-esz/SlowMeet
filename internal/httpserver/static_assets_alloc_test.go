package httpserver

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"strings"
	"testing"

	webassets "SlowMeet/web"
)

// freshGzip encodes data with a writer of its own, the way every asset was
// encoded before the startup writer was shared.
func freshGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The gzip variants are built with one writer reused across the assets. The
// bytes served, and so the compressed ETags browsers hold, must be exactly
// those a writer per asset produced, and an asset must be offered compressed
// in exactly the same cases.
func TestPrecompressedAssetsMatchAFreshWriter(t *testing.T) {
	assets := buildStaticAssets("SlowMeet & <Friends>")
	checked := 0
	err := fs.WalkDir(webassets.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		key := "/" + name
		identity, err := fs.ReadFile(webassets.Files, name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".html") {
			identity = assets.brandedHTML[key]
		}
		want := freshGzip(t, identity)
		got, compressed := assets.precompressed[key]
		if smaller := len(want) < len(identity); compressed != smaller {
			t.Errorf("%s: precompressed=%v, but a gzip variant smaller than the asset exists=%v", name, compressed, smaller)
			return nil
		}
		if !compressed {
			return nil
		}
		checked++
		if !bytes.Equal(got, want) {
			t.Errorf("%s: gzip variant differs from a fresh writer's (%d vs %d bytes)", name, len(got), len(want))
		}
		if cap(got) != len(got) {
			t.Errorf("%s: gzip variant keeps %d spare bytes alive", name, cap(got)-len(got))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no asset was precompressed")
	}
	if root, index := assets.precompressed["/"], assets.precompressed["/index.html"]; !bytes.Equal(root, index) {
		t.Error("the root path and index.html have different gzip variants")
	}
}

// BenchmarkBuildStaticAssets shows what building the embedded assets costs at
// startup: B/op is garbage the first collections have to clear.
func BenchmarkBuildStaticAssets(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		buildStaticAssets("SlowMeet")
	}
}
