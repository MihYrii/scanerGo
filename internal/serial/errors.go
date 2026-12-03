//go:build linux

package serial

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrAlreadyRunning = errors.New("serial: another instance is already running")
	ErrNotRunning     = errors.New("serial: port is not running")
	ErrNoClient       = errors.New("serial: no client connected")
	ErrClosed         = errors.New("serial: port is closed")
	ErrTimeout        = errors.New("serial: write timeout")
)

// Status is the outcome of one send operation.
type Status string

const (
	StatusOK       Status = "ok"
	StatusPartial  Status = "partial"
	StatusFailed   Status = "failed"
	StatusNoClient Status = "no_client"
)

// Result describes the result of writing one wire payload.
type Result struct {
	Status       Status
	BytesWritten int
	TotalBytes   int
	Duration     time.Duration
	Err          error
}

func (r Result) Success() bool { return r.Status == StatusOK && r.Err == nil }

// EventKind is the serial monitor event type.
type EventKind string

const (
	EventOpen       EventKind = "open"
	EventClose      EventKind = "close"
	EventTX         EventKind = "tx"
	EventRX         EventKind = "rx"
	EventDisconnect EventKind = "disconnect"
	EventError      EventKind = "error"
)

// Event is emitted for the GUI monitor and file log.
type Event struct {
	Time       time.Time
	Kind       EventKind
	BarcodeID  string
	Data       []byte
	PayloadLen int
	Status     Status
	Err        error
}

func (e Event) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

// SendRequest is one queued write. Data must be the complete wire sequence.
type SendRequest struct {
	BarcodeID  string
	Data       []byte
	PayloadLen int
}

type sendOp struct {
	req  SendRequest
	resp chan Result
}

func partialError(written, total int, err error) error {
	return fmt.Errorf("serial: partial write %d/%d bytes: %w", written, total, err)
}
