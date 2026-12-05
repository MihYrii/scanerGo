package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"eanscanner/internal/logger"
	"eanscanner/internal/protocol"
	"eanscanner/internal/serial"
	"eanscanner/internal/storage"
)

var (
	ErrBatchStopped = errors.New("app: batch stopped")
	ErrEmptyCode    = errors.New("app: empty code")
)

// Event aliases keep the GUI free of a direct serial dependency.
type Event = serial.Event
type EventKind = serial.EventKind
type Status = serial.Status
type Result = serial.Result

const (
	EventOpen       = serial.EventOpen
	EventClose      = serial.EventClose
	EventTX         = serial.EventTX
	EventRX         = serial.EventRX
	EventDisconnect = serial.EventDisconnect
	EventError      = serial.EventError

	StatusOK       = serial.StatusOK
	StatusPartial  = serial.StatusPartial
	StatusFailed   = serial.StatusFailed
	StatusNoClient = serial.StatusNoClient
)

type Options struct {
	ConfigDir  string
	RuntimeDir string
}

type App struct {
	cfgDir     string
	runtimeDir string
	log        *logger.Logger

	port *serial.Port

	cfgMu sync.RWMutex
	cfg   storage.Config

	queueMu sync.Mutex
	queue   string

	events chan Event

	ctx       context.Context
	cancel    context.CancelFunc
	pumpWG    sync.WaitGroup
	closeOnce sync.Once
}

func New(opts Options) (*App, error) {
	cfgDir := opts.ConfigDir
	if cfgDir == "" {
		var err error
		cfgDir, err = storage.DefaultConfigDir()
		if err != nil {
			return nil, err
		}
	}
	runtimeDir := opts.RuntimeDir
	if runtimeDir == "" {
		runtimeDir = serial.DefaultRuntimeDir()
	}
	if err := storage.EnsureDirs(cfgDir); err != nil {
		return nil, err
	}
	log, err := logger.New(storage.LogsDir(cfgDir))
	if err != nil {
		return nil, err
	}

	a := &App{
		cfgDir:     cfgDir,
		runtimeDir: runtimeDir,
		log:        log,
		events:     make(chan Event, 1024),
	}

	cfg, err := storage.LoadConfig(cfgDir)
	if err != nil {
		var corrupt *storage.CorruptError
		if errors.As(err, &corrupt) {
			log.Error("config corrupted; defaults loaded", "error", err)
			if saveErr := storage.SaveConfig(cfgDir, cfg); saveErr != nil {
				log.Error("save default config failed", "error", saveErr)
			}
		} else {
			log.Error("load config failed", "error", err)
			log.Close()
			return nil, err
		}
	}
	a.cfg = cfg
	if _, statErr := os.Stat(storage.ConfigPath(cfgDir)); errors.Is(statErr, os.ErrNotExist) {
		if saveErr := storage.SaveConfig(cfgDir, cfg); saveErr != nil {
			log.Warn("create default config failed", "error", saveErr)
		}
	}

	queue, err := storage.LoadQueue(cfgDir)
	if err != nil {
		var corrupt *storage.CorruptError
		if errors.As(err, &corrupt) {
			log.Error("queue corrupted; starting empty", "error", err)
		} else {
			log.Error("load queue failed", "error", err)
		}
		queue = ""
	}
	a.queue = queue

	log.Info("application initialized", "config_dir", cfgDir, "runtime_dir", runtimeDir)
	return a, nil
}

func (a *App) Start(ctx context.Context) error {
	if a.port != nil {
		return nil
	}
	a.ctx, a.cancel = context.WithCancel(ctx)
	cfg := a.Config()
	sc := serial.Config{
		RuntimeDir:   a.runtimeDir,
		LinkName:     "ttyScanner",
		PortName:     cfg.PortName,
		Baud:         9600,
		DataBits:     8,
		Parity:       "N",
		StopBits:     1,
		FlowControl:  "none",
		WriteTimeout: 5 * time.Second,
		ReadBackoff:  100 * time.Millisecond,
	}
	port, err := serial.Open(sc, a.log.Logger)
	if err != nil {
		a.cancel()
		return err
	}
	if err := port.Start(a.ctx); err != nil {
		_ = port.Close()
		a.cancel()
		return err
	}
	a.port = port
	a.pumpWG.Add(1)
	go a.pumpEvents(port.Events())
	a.log.Info("application started", "slave", port.SlavePath(), "port_link", port.PortLinkPath())
	return nil
}

func (a *App) pumpEvents(events <-chan serial.Event) {
	defer a.pumpWG.Done()
	defer close(a.events)
	for ev := range events {
		a.logEvent(ev)
		select {
		case a.events <- ev:
		default:
			a.log.Warn("ui event dropped", "kind", ev.Kind)
		}
	}
}

func (a *App) logEvent(ev serial.Event) {
	attrs := []any{
		"kind", ev.Kind,
		"barcode_id", ev.BarcodeID,
		"payload_len", ev.PayloadLen,
		"wire_len", len(ev.Data),
		"hex", protocol.Hex(ev.Data),
		"status", ev.Status,
	}
	if ev.Err != nil {
		attrs = append(attrs, "error", ev.Err)
		a.log.Error("serial event", attrs...)
		return
	}
	a.log.Info("serial event", attrs...)
}

func (a *App) Close() error {
	var err error
	a.closeOnce.Do(func() {
		if a.cancel != nil {
			a.cancel()
		}
		if a.port != nil {
			err = a.port.Close()
		}
		a.pumpWG.Wait()
		if a.log != nil {
			a.log.Info("application stopped")
			_ = a.log.Close()
		}
	})
	return err
}

func (a *App) Events() <-chan Event { return a.events }
func (a *App) ConfigDir() string    { return a.cfgDir }
func (a *App) RuntimeDir() string   { return a.runtimeDir }

func (a *App) SlavePath() string {
	if a.port == nil {
		return ""
	}
	return a.port.SlavePath()
}

func (a *App) PortLinkPath() string {
	if a.port == nil {
		cfg := a.Config()
		return filepath.Join(a.runtimeDir, cfg.PortName)
	}
	return a.port.PortLinkPath()
}

func (a *App) PortName() string {
	if a.port != nil {
		return a.port.PortName()
	}
	return a.Config().PortName
}

func (a *App) Config() storage.Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

func (a *App) SaveConfig(cfg storage.Config) error {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := storage.SaveConfig(a.cfgDir, cfg); err != nil {
		return err
	}
	a.cfgMu.Lock()
	a.cfg = cfg
	a.cfgMu.Unlock()
	a.log.Info("config saved")
	return nil
}

func (a *App) Queue() string {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	return a.queue
}

func (a *App) SetQueue(text string) error {
	a.queueMu.Lock()
	a.queue = text
	a.queueMu.Unlock()
	if err := storage.SaveQueue(a.cfgDir, text); err != nil {
		return err
	}
	a.log.Info("queue saved", "bytes", len(text))
	return nil
}

// Lines returns non-empty queue lines with trailing CR stripped. It preserves
// leading/trailing spaces inside a code.
func (a *App) Lines() []string {
	return SplitLines(a.Queue())
}

// SplitLines splits the queue text, removing only line terminators and empty
// lines. It never trims spaces inside a payload.
func SplitLines(text string) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func (a *App) SendLine(ctx context.Context, text string) (serial.Result, error) {
	text = strings.TrimSuffix(text, "\r")
	if text == "" {
		return serial.Result{}, ErrEmptyCode
	}
	cfg := a.Config()
	payload := []byte(text)
	if cfg.ConvertGS {
		payload = protocol.ConvertGS(payload)
	}
	kind := protocol.Classify(payload)
	term, err := protocol.ParseTerminator(cfg.Terminator)
	if err != nil {
		return serial.Result{}, err
	}
	wire := protocol.Build(payload, kind, protocol.Options{Terminator: term, AIM: cfg.AIM})
	if a.port == nil {
		return serial.Result{}, serial.ErrNotRunning
	}
	res := a.port.Send(ctx, serial.SendRequest{
		BarcodeID:  "",
		Data:       wire,
		PayloadLen: len(payload),
	})
	return res, res.Err
}

type Progress struct {
	Index int
	Total int
	Text  string
	Res   serial.Result
	Err   error
}

// SendQueue waits delaySec once, then sends lines in order (1 -> 2 -> 3).
// Individual failures are reported and do not abort the batch; ctx cancels it.
func (a *App) SendQueue(ctx context.Context, lines []string, delaySec int, progress func(Progress)) error {
	if len(lines) == 0 {
		return ErrEmptyCode
	}
	if err := a.waitDelay(ctx, delaySec); err != nil {
		return err
	}
	for i, line := range lines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := a.SendLine(ctx, line)
		if progress != nil {
			progress(Progress{Index: i + 1, Total: len(lines), Text: line, Res: res, Err: err})
		}
	}
	return nil
}

func (a *App) waitDelay(ctx context.Context, seconds int) error {
	if seconds <= 0 {
		return nil
	}
	d := time.Duration(seconds) * time.Second
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// VerifyPort checks whether path resolves to the current PTY slave.
func (a *App) VerifyPort(path string) (bool, string) {
	if path == "" {
		return false, "порт не выбран"
	}
	if a.port == nil {
		return false, "порт ещё не создан"
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, fmt.Sprintf("не удаётся разрешить %s: %v", path, err)
	}
	if real == a.port.SlavePath() {
		return true, fmt.Sprintf("✓ %s -> %s", path, real)
	}
	return false, fmt.Sprintf("✗ %s -> %s (ожидался %s)", path, real, a.port.SlavePath())
}

// Ports returns serial-looking paths that the target app might select.
func (a *App) Ports() []string {
	seen := map[string]struct{}{}
	add := func(p string) {
		if p == "" {
			return
		}
		seen[p] = struct{}{}
	}
	for _, pattern := range []string{"/dev/ttyUSB*", "/dev/ttyS*"} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			add(m)
		}
	}
	if a.port != nil {
		add(a.port.PortLinkPath())
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
