package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eanscanner/internal/barcode"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if cfg.Serial.Baud != 9600 || cfg.Serial.DataBits != 8 || cfg.Serial.Parity != "N" || cfg.Serial.StopBits != 1 {
		t.Fatalf("unexpected serial defaults: %+v", cfg.Serial)
	}
	if cfg.Language != "ru" || cfg.Validation.Mode != "strict" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestConfigRoundTripBase64(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.Protocol.Prefix = []byte{0x02, 0x00, 0x1d}
	cfg.Protocol.Suffix = []byte{0xff}
	cfg.Protocol.Terminator = "crlf"
	cfg.Language = "en"
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Protocol.Prefix, cfg.Protocol.Prefix) || !bytes.Equal(got.Protocol.Suffix, cfg.Protocol.Suffix) {
		t.Fatalf("binary prefix/suffix not preserved: %+v", got.Protocol)
	}
	if got.Protocol.Terminator != "crlf" || got.Language != "en" {
		t.Fatalf("fields not preserved: %+v", got)
	}
	raw, err := os.ReadFile(ConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "AgAd") {
		t.Fatalf("prefix is not Base64 in JSON: %s", raw)
	}
}

func TestCorruptConfigPreserved(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ConfigPath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	var corrupt *CorruptError
	if !errors.As(err, &corrupt) {
		t.Fatalf("expected CorruptError, got %v", err)
	}
	if cfg.Language != "ru" {
		t.Fatalf("defaults not returned: %+v", cfg)
	}
	if _, statErr := os.Stat(corrupt.Backup); statErr != nil {
		t.Fatalf("corrupt file was not preserved: %v", statErr)
	}
	if _, statErr := os.Stat(ConfigPath(dir)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("corrupt original still present: %v", statErr)
	}
}

func TestInvalidConfigPreserved(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.Language = "de"
	if err := SaveConfig(dir, cfg); err == nil {
		t.Fatal("SaveConfig accepted invalid language")
	}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(ConfigPath(dir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(dir)
	var corrupt *CorruptError
	if !errors.As(err, &corrupt) {
		t.Fatalf("expected CorruptError, got %v", err)
	}
}

func TestBarcodesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	items := []barcode.Barcode{
		{ID: "1", Name: "binary", Type: barcode.TypeDataMatrix, Payload: []byte{0x00, 0x1d, 0xff}},
		{ID: "2", Name: "ean", Type: barcode.TypeEAN13, Payload: []byte("5901234123457")},
	}
	if err := SaveBarcodes(dir, items); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBarcodes(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got[0].Payload, items[0].Payload) {
		t.Fatalf("barcodes not preserved: %+v", got)
	}
	raw, _ := os.ReadFile(BarcodesPath(dir))
	if !strings.Contains(string(raw), "AB3/") {
		t.Fatalf("payload is not Base64: %s", raw)
	}
}

func TestCorruptBarcodesPreserved(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(BarcodesPath(dir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBarcodes(dir)
	var corrupt *CorruptError
	if !errors.As(err, &corrupt) {
		t.Fatalf("expected CorruptError, got %v", err)
	}
	if _, statErr := os.Stat(corrupt.Backup); statErr != nil {
		t.Fatalf("backup missing: %v", statErr)
	}
}

func TestAtomicWriteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := AtomicWriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "second" {
		t.Fatalf("unexpected content %q, %v", raw, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}
