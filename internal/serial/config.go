//go:build linux

package serial

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Config describes the virtual serial port. Physical UART parameters are kept
// for display/config compatibility; Linux PTY does not reproduce them.
type Config struct {
	RuntimeDir   string
	LinkName     string
	Baud         int
	DataBits     int
	Parity       string
	StopBits     int
	FlowControl  string
	WriteTimeout time.Duration
	ReadBackoff  time.Duration
}

func DefaultConfig() Config {
	return Config{
		RuntimeDir:   DefaultRuntimeDir(),
		LinkName:     "ttyScanner",
		Baud:         9600,
		DataBits:     8,
		Parity:       "N",
		StopBits:     1,
		FlowControl:  "none",
		WriteTimeout: 5 * time.Second,
		ReadBackoff:  100 * time.Millisecond,
	}
}

func DefaultRuntimeDir() string {
	return fmt.Sprintf("/run/user/%d/eanscanner", os.Getuid())
}

func (c *Config) Normalize() {
	def := DefaultConfig()
	if c.RuntimeDir == "" {
		c.RuntimeDir = def.RuntimeDir
	}
	if c.LinkName == "" {
		c.LinkName = def.LinkName
	}
	if c.Baud == 0 {
		c.Baud = def.Baud
	}
	if c.DataBits == 0 {
		c.DataBits = def.DataBits
	}
	if c.Parity == "" {
		c.Parity = def.Parity
	}
	if c.StopBits == 0 {
		c.StopBits = def.StopBits
	}
	if c.FlowControl == "" {
		c.FlowControl = def.FlowControl
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = def.WriteTimeout
	}
	if c.ReadBackoff <= 0 {
		c.ReadBackoff = def.ReadBackoff
	}
}

func (c Config) Validate() error {
	if !filepath.IsAbs(c.RuntimeDir) {
		return fmt.Errorf("serial: runtime dir must be absolute: %q", c.RuntimeDir)
	}
	if filepath.Base(c.LinkName) != c.LinkName || c.LinkName == "." || c.LinkName == ".." {
		return fmt.Errorf("serial: invalid link name %q", c.LinkName)
	}
	switch c.Baud {
	case 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200:
	default:
		return fmt.Errorf("serial: unsupported baud rate %d", c.Baud)
	}
	if c.DataBits < 5 || c.DataBits > 8 {
		return fmt.Errorf("serial: data bits must be 5..8")
	}
	switch c.Parity {
	case "N", "E", "O", "M", "S":
	default:
		return fmt.Errorf("serial: invalid parity %q", c.Parity)
	}
	if c.StopBits != 1 && c.StopBits != 2 {
		return fmt.Errorf("serial: stop bits must be 1 or 2")
	}
	switch c.FlowControl {
	case "none", "rtscts", "xonxoff":
	default:
		return fmt.Errorf("serial: invalid flow control %q", c.FlowControl)
	}
	return nil
}

func (c Config) LinkPath() string  { return filepath.Join(c.RuntimeDir, c.LinkName) }
func (c Config) LockPath() string  { return filepath.Join(c.RuntimeDir, "eanscanner.lock") }
func (c Config) SlaveName() string { return c.LinkName }
