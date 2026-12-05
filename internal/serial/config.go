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
	LinkName     string // stable user link, e.g. ttyScanner
	PortName     string // link name exposed to the target app, e.g. ttyUSB99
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
		PortName:     "ttyUSB99",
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
	if c.PortName == "" {
		c.PortName = def.PortName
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

func validLinkName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name &&
		!filepath.IsAbs(name) && name != filepath.Separator
}

func (c Config) Validate() error {
	if !filepath.IsAbs(c.RuntimeDir) {
		return fmt.Errorf("serial: runtime dir must be absolute: %q", c.RuntimeDir)
	}
	if !validLinkName(c.LinkName) {
		return fmt.Errorf("serial: invalid link name %q", c.LinkName)
	}
	if !validLinkName(c.PortName) {
		return fmt.Errorf("serial: invalid port name %q", c.PortName)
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

func (c Config) LinkPath() string     { return filepath.Join(c.RuntimeDir, c.LinkName) }
func (c Config) PortLinkPath() string { return filepath.Join(c.RuntimeDir, c.PortName) }
func (c Config) LockPath() string     { return filepath.Join(c.RuntimeDir, "eanscanner.lock") }
