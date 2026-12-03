package logger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotationKeepsAllDataAndLimit(t *testing.T) {
	dir := t.TempDir()
	w, err := NewRotatingWriter(dir, "test.log", 100, 3)
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for i := 0; i < 15; i++ {
		line := strings.Repeat("x", 20) + "\n"
		want.WriteString(line)
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 4 {
		t.Fatalf("too many log files: %d", len(entries))
	}
	var got strings.Builder
	for _, name := range []string{"test.log", "test.log.1", "test.log.2", "test.log.3"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		got.Write(raw)
	}
	if got.String() != want.String() {
		t.Fatalf("rotated data mismatch: got %d bytes, want %d", got.Len(), want.Len())
	}
}

func TestRotatingWriterReopen(t *testing.T) {
	dir := t.TempDir()
	w, err := NewRotatingWriter(dir, "x.log", 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w2, err := NewRotatingWriter(dir, "x.log", 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w2.Write([]byte("def")); err != nil {
		t.Fatal(err)
	}
	if err := w2.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "x.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "abcdef" {
		t.Fatalf("reopen lost data: %q", raw)
	}
}
