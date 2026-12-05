package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if cfg.Terminator != "none" || cfg.PortName != "ttyUSB99" || !cfg.AIM {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.Terminator = "crlf"
	cfg.AIM = false
	cfg.ConvertGS = true
	cfg.DelaySingleSec = 3
	cfg.DelayBatchSec = 5
	cfg.PortName = "ttyUSB99"
	cfg.TargetPort = "/dev/ttyUSB99"
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Terminator != "crlf" || got.AIM || !got.ConvertGS || got.DelaySingleSec != 3 || got.DelayBatchSec != 5 || got.TargetPort != "/dev/ttyUSB99" {
		t.Fatalf("fields not preserved: %+v", got)
	}
}

func TestConfigInvalid(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.Terminator = "bad"
	if err := SaveConfig(dir, cfg); err == nil {
		t.Fatal("SaveConfig accepted invalid terminator")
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
	if cfg.PortName != "ttyUSB99" {
		t.Fatalf("defaults not returned: %+v", cfg)
	}
	if _, statErr := os.Stat(corrupt.Backup); statErr != nil {
		t.Fatalf("corrupt file was not preserved: %v", statErr)
	}
}

func TestQueueRoundTripBinary(t *testing.T) {
	dir := t.TempDir()
	text := "5901234123457\n010460000000000121ABC\x1d91XYZ\n"
	if err := SaveQueue(dir, text); err != nil {
		t.Fatal(err)
	}
	got, err := LoadQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != text {
		t.Fatalf("queue mismatch: %q", got)
	}
	raw, _ := os.ReadFile(QueuePath(dir))
	if !strings.Contains(string(raw), `\u001d`) && !strings.Contains(string(raw), "\x1d") {
		t.Fatalf("0x1D not preserved in JSON: %s", raw)
	}
}

func TestCorruptQueuePreserved(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(QueuePath(dir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadQueue(dir)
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
