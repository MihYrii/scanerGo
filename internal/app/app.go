package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"eanscanner/internal/barcode"
	"eanscanner/internal/importer"
	"eanscanner/internal/logger"
	"eanscanner/internal/profiles"
	"eanscanner/internal/protocol"
	"eanscanner/internal/serial"
	"eanscanner/internal/storage"
)

var (
	ErrBatchStopped = errors.New("app: batch stopped")
	ErrValidation   = errors.New("app: validation failed")
)

// Event aliases keep the GUI free of a direct serial dependency.
type Event = serial.Event
type EventKind = serial.EventKind
type Status = serial.Status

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

	port     *serial.Port
	barcodes *barcode.Manager
	profiles *profiles.Manager

	cfgMu sync.RWMutex
	cfg   storage.Config

	barcodeMu sync.Mutex
	events    chan serial.Event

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
		events:     make(chan serial.Event, 1024),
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

	items, err := storage.LoadBarcodes(cfgDir)
	if err != nil {
		var corrupt *storage.CorruptError
		if errors.As(err, &corrupt) {
			log.Error("barcodes corrupted; starting empty", "error", err)
		} else {
			log.Error("load barcodes failed", "error", err)
		}
		items = nil
	}
	a.barcodes = barcode.NewManager(items)

	pm, err := profiles.NewManager(storage.ProfilesDir(cfgDir))
	if err != nil {
		log.Error("load profiles failed", "error", err)
		log.Close()
		return nil, err
	}
	for _, warning := range pm.Warnings() {
		log.Warn("profile warning", "error", warning)
	}
	a.profiles = pm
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
		Baud:         cfg.Serial.Baud,
		DataBits:     cfg.Serial.DataBits,
		Parity:       cfg.Serial.Parity,
		StopBits:     cfg.Serial.StopBits,
		FlowControl:  cfg.Serial.FlowControl,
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
	a.log.Info("application started", "link", port.LinkPath(), "slave", port.SlavePath())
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
		"direction", ev.Kind,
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
func (a *App) LinkPath() string     { return filepath.Join(a.runtimeDir, "ttyScanner") }
func (a *App) ConfigDir() string    { return a.cfgDir }
func (a *App) RuntimeDir() string   { return a.runtimeDir }

func (a *App) Config() storage.Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	cfg := a.cfg
	cfg.Protocol.Prefix = append([]byte(nil), cfg.Protocol.Prefix...)
	cfg.Protocol.Suffix = append([]byte(nil), cfg.Protocol.Suffix...)
	return cfg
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
	a.log.Info("config saved", "language", cfg.Language, "validation", cfg.Validation.Mode)
	return nil
}

func (a *App) Barcodes() []barcode.Barcode { return a.barcodes.List() }

func (a *App) persistBarcodes(items []barcode.Barcode) error {
	if err := storage.SaveBarcodes(a.cfgDir, items); err != nil {
		return err
	}
	return a.barcodes.ReplaceAll(items)
}

func (a *App) AddBarcode(b barcode.Barcode) (barcode.Barcode, error) {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	if b.ID == "" {
		b.ID = barcode.NewID()
	}
	if !b.Type.Valid() {
		return barcode.Barcode{}, barcode.ErrInvalidType
	}
	items := a.barcodes.List()
	for _, existing := range items {
		if existing.ID == b.ID {
			return barcode.Barcode{}, barcode.ErrDuplicateID
		}
	}
	items = append(items, b.Clone())
	if err := a.persistBarcodes(items); err != nil {
		return barcode.Barcode{}, err
	}
	return b.Clone(), nil
}

func (a *App) UpdateBarcode(b barcode.Barcode) error {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	items := a.barcodes.List()
	for i := range items {
		if items[i].ID == b.ID {
			items[i] = b.Clone()
			return a.persistBarcodes(items)
		}
	}
	return barcode.ErrNotFound
}

func (a *App) DeleteBarcode(id string) error {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	items := a.barcodes.List()
	for i := range items {
		if items[i].ID == id {
			items = append(items[:i], items[i+1:]...)
			return a.persistBarcodes(items)
		}
	}
	return barcode.ErrNotFound
}

func (a *App) CopyBarcode(id string) (barcode.Barcode, error) {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	src, ok := a.barcodes.Get(id)
	if !ok {
		return barcode.Barcode{}, barcode.ErrNotFound
	}
	name := src.Name
	if name == "" {
		name = "copy"
	} else {
		name += " (copy)"
	}
	cp := barcode.Barcode{
		ID:          barcode.NewID(),
		Name:        name,
		Type:        src.Type,
		Payload:     append([]byte(nil), src.Payload...),
		Description: src.Description,
		ProfileID:   src.ProfileID,
	}
	items := append(a.barcodes.List(), cp)
	if err := a.persistBarcodes(items); err != nil {
		return barcode.Barcode{}, err
	}
	return cp, nil
}

func (a *App) ClearBarcodes() error {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	return a.persistBarcodes(nil)
}

func (a *App) AddImported(recs []importer.Record) (int, error) {
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	items := a.barcodes.List()
	seen := make(map[string]struct{}, len(items)+len(recs))
	for _, b := range items {
		seen[barcode.Key(b.Type, b.Payload)] = struct{}{}
	}
	added := 0
	for _, rec := range recs {
		key := barcode.Key(rec.Type, rec.Payload)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		items = append(items, barcode.Barcode{
			ID:      barcode.NewID(),
			Name:    rec.Name,
			Type:    rec.Type,
			Payload: append([]byte(nil), rec.Payload...),
		})
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if err := a.persistBarcodes(items); err != nil {
		return 0, err
	}
	a.log.Info("import records added", "added", added)
	return added, nil
}

// ImportTXTFile opens and parses a TXT file outside the GUI layer.
func (a *App) ImportTXTFile(path string, typ barcode.Type, opts importer.Options) (importer.Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return importer.Result{}, fmt.Errorf("app: open TXT: %w", err)
	}
	defer f.Close()
	res := importer.ImportTXT(f, typ, opts)
	a.log.Info("TXT imported", "path", path, "records", len(res.Records), "errors", len(res.Errors))
	return res, nil
}

// ImportCSVFile opens and parses a CSV file outside the GUI layer.
func (a *App) ImportCSVFile(path string, opts importer.CSVOptions) (importer.Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return importer.Result{}, fmt.Errorf("app: open CSV: %w", err)
	}
	defer f.Close()
	res := importer.ImportCSV(f, opts)
	a.log.Info("CSV imported", "path", path, "records", len(res.Records), "errors", len(res.Errors))
	return res, nil
}

func (a *App) ExportBarcodes(path string) error {
	if err := storage.ExportBarcodes(path, a.barcodes.List()); err != nil {
		return err
	}
	a.log.Info("barcodes exported", "path", path)
	return nil
}

func (a *App) ImportBarcodes(path string) (int, error) {
	incoming, err := storage.ImportBarcodes(path)
	if err != nil {
		return 0, err
	}
	a.barcodeMu.Lock()
	defer a.barcodeMu.Unlock()
	items := a.barcodes.List()
	ids := make(map[string]struct{}, len(items))
	keys := make(map[string]struct{}, len(items))
	for _, b := range items {
		ids[b.ID] = struct{}{}
		keys[barcode.Key(b.Type, b.Payload)] = struct{}{}
	}
	added := 0
	for _, b := range incoming {
		if _, ok := keys[barcode.Key(b.Type, b.Payload)]; ok {
			continue
		}
		if _, ok := ids[b.ID]; ok || b.ID == "" {
			b.ID = barcode.NewID()
		}
		ids[b.ID] = struct{}{}
		keys[barcode.Key(b.Type, b.Payload)] = struct{}{}
		items = append(items, b.Clone())
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if err := a.persistBarcodes(items); err != nil {
		return 0, err
	}
	a.log.Info("barcodes file imported", "path", path, "added", added)
	return added, nil
}

func (a *App) Profiles() []profiles.Profile { return a.profiles.List("") }

func (a *App) ImportProfile(path string) error {
	if _, err := a.profiles.Import(path); err != nil {
		return err
	}
	a.log.Info("profile imported", "path", path)
	return nil
}

func (a *App) ExportProfile(id, path string) error {
	if err := a.profiles.Export(id, path); err != nil {
		return err
	}
	a.log.Info("profile exported", "id", id, "path", path)
	return nil
}

func (a *App) gs1Profile() *profiles.Profile {
	cfg := a.Config()
	if cfg.GS1ProfileID == "" {
		return nil
	}
	p, ok := a.profiles.Get(cfg.GS1ProfileID)
	if !ok {
		return nil
	}
	return &p
}

// GS1Profile exposes the selected GS1 profile to the GUI editor.
func (a *App) GS1Profile() *profiles.Profile { return a.gs1Profile() }

func (a *App) Validate(b barcode.Barcode) []profiles.Issue {
	switch b.Type {
	case barcode.TypeEAN8, barcode.TypeEAN13:
		if err := barcode.ValidateEAN(b.Payload, b.Type, a.Config().Validation.EANCheckDigit); err != nil {
			return []profiles.Issue{{Severity: profiles.SeverityError, Message: err.Error()}}
		}
		return nil
	case barcode.TypeGS1DataMatrix:
		return profiles.Validate(b.Payload, b.Type, a.gs1Profile(), profiles.Mode(a.Config().Validation.Mode))
	default:
		return nil
	}
}

func (a *App) SendBarcode(ctx context.Context, id string) (serial.Result, error) {
	b, ok := a.barcodes.Get(id)
	if !ok {
		return serial.Result{}, barcode.ErrNotFound
	}
	return a.send(ctx, b)
}

func (a *App) send(ctx context.Context, b barcode.Barcode) (serial.Result, error) {
	cfg := a.Config()
	issues := a.Validate(b)
	blocking := false
	for _, issue := range issues {
		if issue.Severity == profiles.SeverityError {
			blocking = true
			break
		}
	}
	if cfg.Validation.Mode == "strict" && blocking {
		var first error
		for _, issue := range issues {
			if issue.Severity == profiles.SeverityError {
				first = issue
				break
			}
		}
		return serial.Result{}, fmt.Errorf("%w: %s", ErrValidation, first)
	}
	term, err := protocol.ParseTerminator(cfg.Protocol.Terminator)
	if err != nil {
		return serial.Result{}, err
	}
	wire := protocol.Build(b.Payload, b.Type, protocol.Options{
		Prefix:     cfg.Protocol.Prefix,
		Suffix:     cfg.Protocol.Suffix,
		Terminator: term,
		AIM:        cfg.Protocol.AIM,
	})
	if a.port == nil {
		return serial.Result{}, serial.ErrNotRunning
	}
	res := a.port.Send(ctx, serial.SendRequest{
		BarcodeID:  b.ID,
		Data:       wire,
		PayloadLen: len(b.Payload),
	})
	return res, res.Err
}

// BatchProgress is reported for every processed barcode.
type BatchProgress struct {
	Index     int
	Total     int
	BarcodeID string
	Name      string
	Result    serial.Result
	Err       error
}

// BatchControl implements pause/resume/stop for a running batch.
type BatchControl struct {
	mu      sync.Mutex
	paused  bool
	stopped bool
	wake    chan struct{}
}

func NewBatchControl() *BatchControl {
	return &BatchControl{wake: make(chan struct{}, 1)}
}

func (c *BatchControl) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *BatchControl) Pause() {
	c.mu.Lock()
	c.paused = true
	c.mu.Unlock()
}

func (c *BatchControl) Resume() {
	c.mu.Lock()
	c.paused = false
	c.mu.Unlock()
	c.signal()
}

func (c *BatchControl) Stop() {
	c.mu.Lock()
	c.stopped = true
	c.mu.Unlock()
	c.signal()
}

func (c *BatchControl) State() (paused, stopped bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused, c.stopped
}

func (c *BatchControl) wait(ctx context.Context) error {
	for {
		c.mu.Lock()
		if c.stopped {
			c.mu.Unlock()
			return ErrBatchStopped
		}
		if !c.paused {
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.wake:
		}
	}
}

// RunBatch sends ids sequentially through the single TX queue. Individual
// failures are reported and do not abort the batch; stop aborts it.
func (a *App) RunBatch(ctx context.Context, ids []string, delay time.Duration, ctrl *BatchControl, progress func(BatchProgress)) error {
	if ctrl == nil {
		ctrl = NewBatchControl()
	}
	for i, id := range ids {
		if err := ctrl.wait(ctx); err != nil {
			return err
		}
		b, ok := a.barcodes.Get(id)
		if !ok {
			if progress != nil {
				progress(BatchProgress{Index: i + 1, Total: len(ids), BarcodeID: id, Err: barcode.ErrNotFound})
			}
			continue
		}
		res, err := a.send(ctx, b)
		if progress != nil {
			progress(BatchProgress{Index: i + 1, Total: len(ids), BarcodeID: b.ID, Name: b.Name, Result: res, Err: err})
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if delay <= 0 {
			continue
		}
		remaining := delay
		for remaining > 0 {
			step := 50 * time.Millisecond
			if remaining < step {
				step = remaining
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(step):
			}
			if _, stopped := ctrl.State(); stopped {
				return ErrBatchStopped
			}
			remaining -= step
		}
	}
	return nil
}
