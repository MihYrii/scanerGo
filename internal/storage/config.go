package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"eanscanner/internal/barcode"
)

const (
	configFileName   = "config.json"
	barcodesFileName = "barcodes.json"
)

type SerialConfig struct {
	Baud        int    `json:"baud"`
	DataBits    int    `json:"data_bits"`
	Parity      string `json:"parity"`
	StopBits    int    `json:"stop_bits"`
	FlowControl string `json:"flow_control"`
}

type ProtocolConfig struct {
	Prefix           []byte `json:"prefix"`
	Suffix           []byte `json:"suffix"`
	Terminator       string `json:"terminator"`
	AIM              bool   `json:"aim_identifier"`
	InterScanDelayMS int    `json:"inter_scan_delay_ms"`
}

type ValidationConfig struct {
	Mode          string `json:"mode"`
	EANCheckDigit bool   `json:"ean_check_digit"`
}

// Config is the complete persistent application configuration.
type Config struct {
	Version          int              `json:"version"`
	Serial           SerialConfig     `json:"serial"`
	Protocol         ProtocolConfig   `json:"protocol"`
	Validation       ValidationConfig `json:"validation"`
	Language         string           `json:"language"`
	ScannerProfileID string           `json:"scanner_profile_id,omitempty"`
	GS1ProfileID     string           `json:"gs1_profile_id,omitempty"`
}

func DefaultConfig() Config {
	return Config{
		Version: 1,
		Serial: SerialConfig{
			Baud:        9600,
			DataBits:    8,
			Parity:      "N",
			StopBits:    1,
			FlowControl: "none",
		},
		Protocol: ProtocolConfig{
			Terminator:       "none",
			AIM:              true,
			InterScanDelayMS: 0,
		},
		Validation: ValidationConfig{
			Mode:          "strict",
			EANCheckDigit: true,
		},
		Language: "ru",
	}
}

// Normalize fills zero values with defaults, normalizes case and clamps the
// delay. It does not hide invalid non-zero values; Validate still rejects them.
func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.Version == 0 {
		c.Version = def.Version
	}
	if c.Serial.Baud == 0 {
		c.Serial.Baud = def.Serial.Baud
	}
	if c.Serial.DataBits == 0 {
		c.Serial.DataBits = def.Serial.DataBits
	}
	c.Serial.Parity = strings.ToUpper(strings.TrimSpace(c.Serial.Parity))
	if c.Serial.Parity == "" {
		c.Serial.Parity = def.Serial.Parity
	}
	if c.Serial.StopBits == 0 {
		c.Serial.StopBits = def.Serial.StopBits
	}
	c.Serial.FlowControl = strings.ToLower(strings.TrimSpace(c.Serial.FlowControl))
	if c.Serial.FlowControl == "" {
		c.Serial.FlowControl = def.Serial.FlowControl
	}
	c.Protocol.Terminator = strings.ToLower(strings.TrimSpace(c.Protocol.Terminator))
	if c.Protocol.Terminator == "" {
		c.Protocol.Terminator = def.Protocol.Terminator
	}
	if c.Protocol.InterScanDelayMS < 0 {
		c.Protocol.InterScanDelayMS = 0
	}
	if c.Protocol.InterScanDelayMS > 10000 {
		c.Protocol.InterScanDelayMS = 10000
	}
	c.Validation.Mode = strings.ToLower(strings.TrimSpace(c.Validation.Mode))
	if c.Validation.Mode == "" {
		c.Validation.Mode = def.Validation.Mode
	}
	c.Language = strings.ToLower(strings.TrimSpace(c.Language))
	if c.Language == "" {
		c.Language = def.Language
	}
	c.Protocol.Prefix = append([]byte(nil), c.Protocol.Prefix...)
	c.Protocol.Suffix = append([]byte(nil), c.Protocol.Suffix...)
}

func (c Config) Validate() error {
	var errs []error
	switch c.Serial.Baud {
	case 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200:
	default:
		errs = append(errs, fmt.Errorf("unsupported baud rate %d", c.Serial.Baud))
	}
	if c.Serial.DataBits < 5 || c.Serial.DataBits > 8 {
		errs = append(errs, fmt.Errorf("data bits must be 5..8, got %d", c.Serial.DataBits))
	}
	switch c.Serial.Parity {
	case "N", "E", "O", "M", "S":
	default:
		errs = append(errs, fmt.Errorf("invalid parity %q", c.Serial.Parity))
	}
	if c.Serial.StopBits != 1 && c.Serial.StopBits != 2 {
		errs = append(errs, fmt.Errorf("stop bits must be 1 or 2, got %d", c.Serial.StopBits))
	}
	switch c.Serial.FlowControl {
	case "none", "rtscts", "xonxoff":
	default:
		errs = append(errs, fmt.Errorf("invalid flow control %q", c.Serial.FlowControl))
	}
	switch c.Protocol.Terminator {
	case "none", "cr", "lf", "crlf":
	default:
		errs = append(errs, fmt.Errorf("invalid terminator %q", c.Protocol.Terminator))
	}
	if c.Protocol.InterScanDelayMS < 0 || c.Protocol.InterScanDelayMS > 10000 {
		errs = append(errs, fmt.Errorf("inter-scan delay must be 0..10000 ms, got %d", c.Protocol.InterScanDelayMS))
	}
	switch c.Validation.Mode {
	case "strict", "free":
	default:
		errs = append(errs, fmt.Errorf("invalid validation mode %q", c.Validation.Mode))
	}
	switch c.Language {
	case "ru", "en":
	default:
		errs = append(errs, fmt.Errorf("invalid language %q", c.Language))
	}
	return errors.Join(errs...)
}

// CorruptError indicates that a JSON file was preserved but could not be used.
type CorruptError struct {
	Path   string
	Backup string
	Err    error
}

func (e *CorruptError) Error() string {
	if e.Backup != "" {
		return fmt.Sprintf("storage: corrupt file %s (preserved as %s): %v", e.Path, e.Backup, e.Err)
	}
	return fmt.Sprintf("storage: corrupt file %s: %v", e.Path, e.Err)
}

func (e *CorruptError) Unwrap() error { return e.Err }

func ConfigPath(dir string) string   { return filepath.Join(dir, configFileName) }
func BarcodesPath(dir string) string { return filepath.Join(dir, barcodesFileName) }
func ProfilesDir(dir string) string  { return filepath.Join(dir, "profiles") }
func LogsDir(dir string) string      { return filepath.Join(dir, "logs") }

// DefaultConfigDir resolves ~/.config/eanscanner-serial (XDG-aware).
func DefaultConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("storage: resolve config dir: %w", err)
	}
	return filepath.Join(base, "eanscanner-serial"), nil
}

// EnsureDirs creates the config, profiles and logs directories with 0700.
func EnsureDirs(dir string) error {
	for _, d := range []string{dir, ProfilesDir(dir), LogsDir(dir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("storage: create %s: %w", d, err)
		}
	}
	return nil
}

// LoadConfig loads config.json. A missing file yields defaults. A corrupt or
// invalid file is preserved as config.json.corrupt-<UTC> and defaults are
// returned together with a *CorruptError.
func LoadConfig(dir string) (Config, error) {
	path := ConfigPath(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return DefaultConfig(), fmt.Errorf("storage: read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		backup, qerr := quarantine(path)
		if qerr != nil {
			return DefaultConfig(), fmt.Errorf("storage: parse config: %w (quarantine failed: %v)", err, qerr)
		}
		return DefaultConfig(), &CorruptError{Path: path, Backup: backup, Err: err}
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		backup, qerr := quarantine(path)
		if qerr != nil {
			return DefaultConfig(), fmt.Errorf("storage: invalid config: %w (quarantine failed: %v)", err, qerr)
		}
		return DefaultConfig(), &CorruptError{Path: path, Backup: backup, Err: err}
	}
	return cfg, nil
}

// SaveConfig validates and atomically writes config.json.
func SaveConfig(dir string, cfg Config) error {
	if err := EnsureDirs(dir); err != nil {
		return err
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal config: %w", err)
	}
	raw = append(raw, '\n')
	return AtomicWriteFile(ConfigPath(dir), raw, 0o600)
}

type barcodesFile struct {
	Version  int               `json:"version"`
	Barcodes []barcode.Barcode `json:"barcodes"`
}

// LoadBarcodes loads barcodes.json. A missing file yields an empty list. A
// corrupt file is preserved and an empty list is returned with a *CorruptError.
func LoadBarcodes(dir string) ([]barcode.Barcode, error) {
	path := BarcodesPath(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("storage: read barcodes: %w", err)
	}
	var file barcodesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		backup, qerr := quarantine(path)
		if qerr != nil {
			return nil, fmt.Errorf("storage: parse barcodes: %w (quarantine failed: %v)", err, qerr)
		}
		return nil, &CorruptError{Path: path, Backup: backup, Err: err}
	}
	return file.Barcodes, nil
}

// SaveBarcodes atomically writes barcodes.json (payloads as Base64 via []byte).
func SaveBarcodes(dir string, items []barcode.Barcode) error {
	if err := EnsureDirs(dir); err != nil {
		return err
	}
	if items == nil {
		items = []barcode.Barcode{}
	}
	raw, err := json.MarshalIndent(barcodesFile{Version: 1, Barcodes: items}, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal barcodes: %w", err)
	}
	raw = append(raw, '\n')
	return AtomicWriteFile(BarcodesPath(dir), raw, 0o600)
}

func quarantine(path string) (string, error) {
	backup := fmt.Sprintf("%s.corrupt-%s", path, time.Now().UTC().Format("20060102T150405Z"))
	for i := 1; ; i++ {
		if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
			break
		}
		backup = fmt.Sprintf("%s.corrupt-%s-%d", path, time.Now().UTC().Format("20060102T150405Z"), i)
	}
	if err := os.Rename(path, backup); err == nil {
		return backup, nil
	} else {
		// Rename may fail across filesystems or on Windows with an open handle;
		// copy instead and leave the original in place if the copy fails.
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return "", errors.Join(err, rerr)
		}
		if werr := os.WriteFile(backup, raw, 0o600); werr != nil {
			return "", errors.Join(err, werr)
		}
		return backup, nil
	}
}
