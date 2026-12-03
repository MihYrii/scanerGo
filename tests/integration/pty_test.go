//go:build linux && integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"eanscanner/internal/barcode"
	"eanscanner/internal/protocol"
	"eanscanner/internal/serial"
)

func newPort(t *testing.T) (*serial.Port, context.Context) {
	t.Helper()
	cfg := serial.DefaultConfig()
	cfg.RuntimeDir = filepath.Join(t.TempDir(), "eanscanner")
	cfg.LinkName = "ttyScanner"
	cfg.WriteTimeout = 2 * time.Second
	cfg.ReadBackoff = 20 * time.Millisecond
	p, err := serial.Open(cfg, slog.Default())
	if err != nil {
		t.Fatalf("serial.Open: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := p.Start(ctx); err != nil {
		_ = p.Close()
		cancel()
		t.Fatalf("port.Start: %v", err)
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
		t.Fatalf("open client %s: %v", p.LinkPath(), err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

type readResult struct {
	b   []byte
	err error
}

func readN(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	ch := make(chan readResult, 1)
	go func() {
		buf := make([]byte, n)
		_, err := io.ReadFull(r, buf)
		ch <- readResult{b: buf, err: err}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("read %d bytes: %v", n, res.err)
		}
		return res.b
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout reading %d bytes", n)
		return nil
	}
}

func waitEvent(t *testing.T, ch <-chan serial.Event, kind serial.EventKind) serial.Event {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed while waiting for %s", kind)
			}
			if ev.Kind == kind {
				return ev
			}
		case <-deadline:
			t.Fatalf("timeout waiting for event %s", kind)
		}
	}
}

func sendAndCompare(t *testing.T, p *serial.Port, ctx context.Context, client *os.File, wire []byte) {
	t.Helper()
	res := p.Send(ctx, serial.SendRequest{BarcodeID: "test", Data: wire, PayloadLen: len(wire)})
	if !res.Success() {
		t.Fatalf("send failed: status=%s written=%d/%d err=%v", res.Status, res.BytesWritten, res.TotalBytes, res.Err)
	}
	got := readN(t, client, len(wire))
	if !bytes.Equal(got, wire) {
		t.Fatalf("wire mismatch:\n got % X\nwant % X", got, wire)
	}
}

func TestTXByteExact(t *testing.T) {
	p, ctx := newPort(t)
	client := openClient(t, p)

	ean := []byte("5901234123457")
	sendAndCompare(t, p, ctx, client, ean)

	dm := []byte{0x00, 0x01, 0x1d, 0xff, 'D', 'M'}
	sendAndCompare(t, p, ctx, client, dm)

	gs1 := protocol.Build([]byte("010460000000000121ABC\x1d91XYZ"), barcode.TypeGS1DataMatrix, protocol.Options{
		Prefix: []byte{0x02},
		Suffix: []byte{0x03},
		AIM:    true,
	})
	if !bytes.HasPrefix(gs1, []byte{0x02}) || !bytes.Contains(gs1, []byte("]d2")) {
		t.Fatalf("unexpected GS1 wire: % X", gs1)
	}
	sendAndCompare(t, p, ctx, client, gs1)

	for _, term := range []protocol.Terminator{protocol.TermNone, protocol.TermCR, protocol.TermLF, protocol.TermCRLF} {
		wire := protocol.Build([]byte("term"), barcode.TypeDataMatrix, protocol.Options{Terminator: term})
		sendAndCompare(t, p, ctx, client, wire)
	}
}

func TestRXFromClient(t *testing.T) {
	p, _ := newPort(t)
	client := openClient(t, p)
	payload := []byte("RX\x1dDATA\x00\xff")
	if _, err := client.Write(payload); err != nil {
		t.Fatalf("client write: %v", err)
	}
	ev := waitEvent(t, p.Events(), serial.EventRX)
	if !bytes.Equal(ev.Data, payload) {
		t.Fatalf("RX mismatch: got % X, want % X", ev.Data, payload)
	}
}

func TestDisconnectAndReconnect(t *testing.T) {
	p, ctx := newPort(t)
	client := openClient(t, p)
	sendAndCompare(t, p, ctx, client, []byte("before"))
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, p.Events(), serial.EventDisconnect)

	client2, err := os.OpenFile(p.LinkPath(), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("reopen client: %v", err)
	}
	defer client2.Close()
	sendAndCompare(t, p, ctx, client2, []byte("after"))
}

func TestLinkCleanupAndStaleRecovery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "eanscanner")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "ttyScanner")
	if err := os.Symlink("/dev/null", link); err != nil {
		t.Fatal(err)
	}
	cfg := serial.DefaultConfig()
	cfg.RuntimeDir = dir
	cfg.LinkName = "ttyScanner"
	cfg.ReadBackoff = 20 * time.Millisecond
	p, err := serial.Open(cfg, slog.Default())
	if err != nil {
		t.Fatalf("Open over stale link: %v", err)
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if target == "/dev/null" || target != p.SlavePath() {
		t.Fatalf("stale link was not replaced: %s", target)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link was not removed on close: %v", err)
	}
}

func TestFlockSecondInstance(t *testing.T) {
	cfg := serial.DefaultConfig()
	cfg.RuntimeDir = filepath.Join(t.TempDir(), "eanscanner")
	cfg.LinkName = "ttyScanner"
	cfg.ReadBackoff = 20 * time.Millisecond
	p1, err := serial.Open(cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := serial.Open(cfg, slog.Default()); !errors.Is(err, serial.ErrAlreadyRunning) {
		t.Fatalf("second instance: got %v, want ErrAlreadyRunning", err)
	}
	if err := p1.Close(); err != nil {
		t.Fatal(err)
	}
	p2, err := serial.Open(cfg, slog.Default())
	if err != nil {
		t.Fatalf("open after first close: %v", err)
	}
	_ = p2.Close()
}

func TestFileDescriptorsDoNotLeak(t *testing.T) {
	cfg := serial.DefaultConfig()
	cfg.RuntimeDir = filepath.Join(t.TempDir(), "eanscanner")
	cfg.LinkName = "ttyScanner"
	cfg.ReadBackoff = 10 * time.Millisecond
	before := fdCount(t)
	for i := 0; i < 10; i++ {
		p, err := serial.Open(cfg, slog.Default())
		if err != nil {
			t.Fatalf("open #%d: %v", i, err)
		}
		if err := p.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
	after := fdCount(t)
	if after-before > 1 {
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
