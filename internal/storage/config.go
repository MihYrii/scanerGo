package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	configFileName = "config.json"
	queueFileName  = "queue.json"
)

// Config is the persistent application configuration. The simplified version
// keeps only what the single-window UI needs.
type Config struct {
	Version        int    `json:"version"`
	Terminator     string `json:"terminator"`            // none / cr / lf / crlf
	AIM            bool   `json:"aim_identifier"`        // prepend ]d2 for GS1 DataMatrix
	ConvertGS      bool   `json:"convert_gs"`            // convert [GS]/<GS>/\x1D to 0x1D on send
	DelaySingleSec int    `json:"delay_single_sec"`      // 0..3600
	DelayBatchSec  int    `json:"delay_batch_sec"`       // 0..3600
	PortName       string `json:"port_name"`             // runtime link name, e.g. ttyUSB99
	TargetPort     string `json:"target_port,omitempty"` // selected /dev/ttyUSB* path
}

func DefaultConfig() Config {
	return Config{
		Version:        1,
		Terminator:     "none",
		AIM:            true,
		ConvertGS:      false,
		DelaySingleSec: 0,
		DelayBatchSec:  0,
		PortName:       "ttyUSB99",
	}
}

func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.Version == 0 {
		c.Version = def.Version
	}
	c.Terminator = strings.ToLower(strings.TrimSpace(c.Terminator))
	if c.Terminator == "" {
		c.Terminator = def.Terminator
	}
	if c.PortName == "" {
		c.PortName = def.PortName
	}
	c.PortName = strings.TrimSpace(c.PortName)
	if c.DelaySingleSec < 0 {
		c.DelaySingleSec = 0
	}
	if c.DelaySingleSec > 3600 {
		c.DelaySingleSec = 3600
	}
	if c.DelayBatchSec < 0 {
		c.DelayBatchSec = 0
	}
	if c.DelayBatchSec > 3600 {
		c.DelayBatchSec = 3600
	}
}

func (c Config) Validate() error {
	var errs []error
	switch c.Terminator {
	case "none", "cr", "lf", "crlf":
	default:
		errs = append(errs, fmt.Errorf("invalid terminator %q", c.Terminator))
	}
	if c.DelaySingleSec < 0 || c.DelaySingleSec > 3600 {
		errs = append(errs, fmt.Errorf("delay_single_sec must be 0..3600"))
	}
	if c.DelayBatchSec < 0 || c.DelayBatchSec > 3600 {
		errs = append(errs, fmt.Errorf("delay_batch_sec must be 0..3600"))
	}
	if c.PortName == "." || c.PortName == ".." || filepath.Base(c.PortName) != c.PortName ||
		strings.ContainsAny(c.PortName, `/\`) {
		errs = append(errs, fmt.Errorf("invalid port name %q", c.PortName))
	}
	if c.TargetPort != "" && !strings.HasPrefix(c.TargetPort, "/") {
		errs = append(errs, fmt.Errorf("target port must be an absolute path"))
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

func ConfigPath(dir string) string { return filepath.Join(dir, configFileName) }
func QueuePath(dir string) string  { return filepath.Join(dir, queueFileName) }
func LogsDir(dir string) string    { return filepath.Join(dir, "logs") }

// DefaultConfigDir resolves ~/.config/eanscanner-serial (XDG-aware).
func DefaultConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("storage: resolve config dir: %w", err)
	}
	return filepath.Join(base, "eanscanner-serial"), nil
}

// EnsureDirs creates the config and logs directories with 0700.
func EnsureDirs(dir string) error {
	for _, d := range []string{dir, LogsDir(dir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("storage: create %s: %w", d, err)
		}
	}
	return nil
}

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

type queueFile struct {
	Version int    `json:"version"`
	Queue   string `json:"queue"`
}

// LoadQueue returns the saved queue text. A missing file yields an empty string.
func LoadQueue(dir string) (string, error) {
	path := QueuePath(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("storage: read queue: %w", err)
	}
	var file queueFile
	if err := json.Unmarshal(raw, &file); err != nil {
		backup, qerr := quarantine(path)
		if qerr != nil {
			return "", fmt.Errorf("storage: parse queue: %w (quarantine failed: %v)", err, qerr)
		}
		return "", &CorruptError{Path: path, Backup: backup, Err: err}
	}
	return file.Queue, nil
}

// SaveQueue atomically writes the queue text. A Go string preserves embedded
// control bytes such as 0x1D; JSON escapes them and round-trips exactly.
func SaveQueue(dir, text string) error {
	if err := EnsureDirs(dir); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(queueFile{Version: 1, Queue: text}, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal queue: %w", err)
	}
	raw = append(raw, '\n')
	return AtomicWriteFile(QueuePath(dir), raw, 0o600)
}

func quarantine(path string) (string, error) {
	backup := fmt.Sprintf("%s.corrupt-%s", path, time.Now().UTC().Format("20060102T150405Z"))
	for i := 1; ; i++ {
		if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
			break
		}
		backup = fmt.Sprintf("%s.corrupt-%s-%d", path, time.Now().UTC().Format("20060102T150405Z"), i)
	}
	renameErr := os.Rename(path, backup)
	if renameErr == nil {
		return backup, nil
	}
	raw, rerr := os.ReadFile(path)
	if rerr != nil {
		return "", errors.Join(renameErr, rerr)
	}
	if werr := os.WriteFile(backup, raw, 0o600); werr != nil {
		return "", errors.Join(renameErr, werr)
	}
	return backup, nil
}
