package artifact

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func createTestTarGz(t *testing.T, path string, entries []struct {
	name string
	body string
	typ  byte
	link string
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o644,
			Size:     int64(len(e.body)),
			Typeflag: e.typ,
			Linkname: e.link,
		}
		if e.typ == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSafeExtractRejectsTraversalAndSymlinks(t *testing.T) {
	tmp := t.TempDir()

	travArchive := filepath.Join(tmp, "trav.tar.gz")
	createTestTarGz(t, travArchive, []struct {
		name string
		body string
		typ  byte
		link string
	}{
		{name: "../../etc/passwd", body: "evil", typ: tar.TypeReg},
	})
	if err := SafeExtractTarGz(travArchive, filepath.Join(tmp, "out1"), 1024*1024); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal, got %v", err)
	}

	symArchive := filepath.Join(tmp, "sym.tar.gz")
	createTestTarGz(t, symArchive, []struct {
		name string
		body string
		typ  byte
		link string
	}{
		{name: "escape", typ: tar.TypeSymlink, link: "/etc/shadow"},
	})
	if err := SafeExtractTarGz(symArchive, filepath.Join(tmp, "out2"), 1024*1024); !errors.Is(err, ErrUnsafeLink) {
		t.Fatalf("expected ErrUnsafeLink, got %v", err)
	}
}

func TestVerifyFileSHA256Mismatch(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "app.tar.gz")
	if err := os.WriteFile(f, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := VerifyFileSHA256(f, "0000000000000000000000000000000000000000000000000000000000000000")
	if !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch, got %v", err)
	}
}

func TestParseAndValidateManifestRejectsUnsupportedPreset(t *testing.T) {
	sha := "0000000000000000000000000000000000000000"
	digest := "0000000000000000000000000000000000000000000000000000000000000000"
	cases := []struct {
		preset  string
		allowed bool
	}{
		{"react-static", true},
		{"go-binary", true},
		{"go-container", false},
		{"nextjs-node", true},
		{"go-react-embedded", false},
	}
	for _, tc := range cases {
		data := []byte(`{"schema_version":1,"project_id":"proj_abc","commit_sha":"` + sha +
			`","preset":"` + tc.preset + `","artifact":"app.tar.gz","sha256":"` + digest +
			`","created_at":"2026-01-01T00:00:00Z","entrypoint":"bin/app"}`)
		_, err := ParseAndValidateManifest(data, "")
		if tc.allowed && err != nil {
			t.Fatalf("preset %s should be accepted: %v", tc.preset, err)
		}
		if !tc.allowed && !errors.Is(err, ErrInvalidManifest) {
			t.Fatalf("preset %s should be rejected with ErrInvalidManifest, got %v", tc.preset, err)
		}
	}
}
