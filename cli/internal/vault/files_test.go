package vault

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHashFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := HashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Fatalf("HashFile = %q, want %q", got, want)
	}
}

func TestCopyAtomicOverwritesAndCreatesDirs(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.js")
	dst := filepath.Join(tmp, "missing", "sub", "main.js")

	if err := os.WriteFile(src, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CopyAtomic(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "one" {
		t.Fatalf("dst = %q, want one", b)
	}

	if err := os.WriteFile(src, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CopyAtomic(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "two" {
		t.Fatalf("dst = %q, want two", b)
	}

	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "main.js" {
		t.Fatalf("unexpected dir contents: %v", entries)
	}
}

func TestReadManifestID(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"id":"dataview","version":"0.5.68"}`)
	id, err := ReadManifestID(dir)
	if err != nil || id != "dataview" {
		t.Fatalf("got %q, %v; want dataview", id, err)
	}
	write(`{"version":"1"}`)
	if _, err := ReadManifestID(dir); err == nil {
		t.Fatal("expected error for missing id")
	}
}
