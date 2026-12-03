//go:build linux && load

package system

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"eanscanner/internal/serial"
)

func newPort(t *testing.T) (*serial.Port, context.Context) {
	t.Helper()
	cfg := serial.DefaultConfig()
	cfg.RuntimeDir = filepath.Join(t.TempDir(), "eanscanner")
	cfg.LinkName = "ttyScanner"
	cfg.WriteTimeout = 5 * time.Second
	cfg.ReadBackoff = 10 * time.Millisecond
	p, err := serial.Open(cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := p.Start(ctx); err != nil {
		_ = p.Close()
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = p.Close()
	})
	return p, ctx
}

func openClient(t *testing.T, p *serial.Port) *os.File {
	t.Helper()
	f, err := os.OpenFile(p.LinkPath(), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestSendMany(t *testing.T) {
	runMany(t, 1000)
}

func TestSendTenThousand(t *testing.T) {
	if testing.Short() {
		t.Skip("10k send test skipped in short mode")
	}
	runMany(t, 10000)
}

func runMany(t *testing.T, count int) {
	p, ctx := newPort(t)
	client := openClient(t, p)
	payload := []byte("010460000000000121LOADTEST")
	for i := 0; i < count; i++ {
		res := p.Send(ctx, serial.SendRequest{BarcodeID: "load", Data: payload, PayloadLen: len(payload)})
		if !res.Success() {
			t.Fatalf("send #%d: %s %v", i, res.Status, res.Err)
		}
		got := make([]byte, len(payload))
		if _, err := io.ReadFull(client, got); err != nil {
			t.Fatalf("read #%d: %v", i, err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("byte mismatch at #%d", i)
		}
	}
}

func TestSendLongPayload(t *testing.T) {
	p, ctx := newPort(t)
	client := openClient(t, p)
	payload := bytes.Repeat([]byte{0x00, 0x1d, 0x0a, 0xff, 'A'}, 2000) // 10 KB
	ch := make(chan error, 1)
	go func() {
		got := make([]byte, len(payload))
		_, err := io.ReadFull(client, got)
		if err == nil && !bytes.Equal(got, payload) {
			err = io.ErrUnexpectedEOF
		}
		ch <- err
	}()
	res := p.Send(ctx, serial.SendRequest{BarcodeID: "long", Data: payload, PayloadLen: len(payload)})
	if !res.Success() {
		t.Fatalf("send: %s %v", res.Status, res.Err)
	}
	select {
	case err := <-ch:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout reading long payload")
	}
}

func TestManyRecordsNoFDLeak(t *testing.T) {
	before := fdCount(t)
	for i := 0; i < 50; i++ {
		p, _ := newPort(t)
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
	after := fdCount(t)
	if after-before > 2 {
		t.Fatalf("fd leak: before=%d after=%d", before, after)
	}
}

func fdCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}
