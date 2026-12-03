package logger

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// RotatingWriter is a size-based rotating file writer. It keeps the active
// file and up to maxArchives numbered archives. It is safe for concurrent use.
type RotatingWriter struct {
	mu          sync.Mutex
	dir         string
	base        string
	maxSize     int64
	maxArchives int
	file        *os.File
	size        int64
}

func NewRotatingWriter(dir, base string, maxSize int64, maxArchives int) (*RotatingWriter, error) {
	if maxSize <= 0 {
		return nil, fmt.Errorf("logger: max size must be positive")
	}
	if maxArchives < 0 {
		return nil, fmt.Errorf("logger: max archives must be >= 0")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("logger: create dir: %w", err)
	}
	w := &RotatingWriter{
		dir:         dir,
		base:        base,
		maxSize:     maxSize,
		maxArchives: maxArchives,
	}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *RotatingWriter) path() string { return filepath.Join(w.dir, w.base) }

func (w *RotatingWriter) open() error {
	f, err := os.OpenFile(w.path(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("logger: open log: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("logger: stat log: %w", err)
	}
	w.file = f
	w.size = st.Size()
	return nil
}

func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxSize {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingWriter) rotateLocked() error {
	if err := w.file.Close(); err != nil {
		return fmt.Errorf("logger: close before rotate: %w", err)
	}
	w.file = nil
	if w.maxArchives > 0 {
		_ = os.Remove(fmt.Sprintf("%s.%d", w.path(), w.maxArchives))
		for i := w.maxArchives - 1; i >= 1; i-- {
			from := fmt.Sprintf("%s.%d", w.path(), i)
			to := fmt.Sprintf("%s.%d", w.path(), i+1)
			_ = os.Remove(to)
			if err := os.Rename(from, to); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("logger: rotate %s: %w", from, err)
			}
		}
		if err := os.Rename(w.path(), w.path()+".1"); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("logger: rotate active log: %w", err)
		}
	} else {
		_ = os.Remove(w.path())
	}
	return w.open()
}

func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// Logger bundles a JSON slog logger with its rotating writer.
type Logger struct {
	*slog.Logger
	writer *RotatingWriter
}

// New creates logs/eanscanner.log with 10 MiB rotation and 5 archives.
func New(dir string) (*Logger, error) {
	w, err := NewRotatingWriter(dir, "eanscanner.log", 10*1024*1024, 5)
	if err != nil {
		return nil, err
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})
	return &Logger{Logger: slog.New(handler), writer: w}, nil
}

func (l *Logger) Close() error { return l.writer.Close() }

// Ensure interface compliance for callers that want an io.Closer.
var _ io.Closer = (*Logger)(nil)
