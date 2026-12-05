//go:build linux

package serial

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// Port owns the PTY master, the stable symlink and the single TX queue.
type Port struct {
	cfg       Config
	log       *slog.Logger
	master    *os.File
	fd        int
	slavePath string
	linkPath  string
	lockFile  *os.File

	events chan Event
	sendCh chan sendOp

	portLinkPath string

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	started   atomic.Bool
	closeOnce sync.Once

	stateMu      sync.Mutex
	disconnected bool
}

// Open creates the runtime directory, takes the flock, creates the PTY, sets
// raw termios and atomically publishes the stable symlink. Start must be called
// to begin reading and writing.
func Open(cfg Config, log *slog.Logger) (*Port, error) {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	parent := filepath.Dir(cfg.RuntimeDir)
	if _, err := os.Stat(parent); err != nil {
		return nil, fmt.Errorf("serial: runtime parent %s is unavailable: %w", parent, err)
	}
	if err := os.MkdirAll(cfg.RuntimeDir, 0o700); err != nil {
		return nil, fmt.Errorf("serial: create runtime dir: %w", err)
	}
	if err := os.Chmod(cfg.RuntimeDir, 0o700); err != nil {
		return nil, fmt.Errorf("serial: chmod runtime dir: %w", err)
	}

	lock, err := acquireLock(cfg.LockPath())
	if err != nil {
		return nil, err
	}

	master, slave, err := pty.Open()
	if err != nil {
		releaseLock(lock)
		return nil, fmt.Errorf("serial: open pty: %w", err)
	}
	cleanup := func() {
		_ = master.Close()
		releaseLock(lock)
	}
	slavePath := slave.Name()
	if err := configureTermios(slave, cfg); err != nil {
		_ = slave.Close()
		cleanup()
		return nil, err
	}
	if err := unix.SetNonblock(int(master.Fd()), true); err != nil {
		_ = slave.Close()
		cleanup()
		return nil, fmt.Errorf("serial: set master nonblocking: %w", err)
	}
	if err := slave.Close(); err != nil {
		cleanup()
		return nil, fmt.Errorf("serial: close slave: %w", err)
	}

	p := &Port{
		cfg:          cfg,
		log:          log,
		master:       master,
		fd:           int(master.Fd()),
		slavePath:    slavePath,
		linkPath:     cfg.LinkPath(),
		portLinkPath: cfg.PortLinkPath(),
		lockFile:     lock,
		events:       make(chan Event, 1024),
		sendCh:       make(chan sendOp, 64),
	}
	for _, link := range []string{p.linkPath, p.portLinkPath} {
		if err := p.publishLink(link); err != nil {
			_ = master.Close()
			releaseLock(lock)
			return nil, err
		}
	}
	p.log.Info("pty opened", "slave", slavePath, "link", p.linkPath, "port_link", p.portLinkPath)
	return p, nil
}

func acquireLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("serial: open lock: %w", err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("serial: flock: %w", err)
	}
	return f, nil
}

func releaseLock(f *os.File) {
	if f == nil {
		return
	}
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	_ = f.Close()
}

func (p *Port) publishLink(link string) error {
	if fi, err := os.Lstat(link); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("serial: %s exists and is not a symlink", link)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("serial: inspect link: %w", err)
	}
	tmp := fmt.Sprintf("%s.tmp.%d", link, os.Getpid())
	_ = os.Remove(tmp)
	if err := os.Symlink(p.slavePath, tmp); err != nil {
		return fmt.Errorf("serial: create temp link: %w", err)
	}
	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("serial: publish link: %w", err)
	}
	return nil
}

func (p *Port) removeOwnLink() {
	for _, link := range []string{p.linkPath, p.portLinkPath} {
		target, err := os.Readlink(link)
		if err != nil {
			continue
		}
		if target == p.slavePath {
			if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
				p.log.Warn("remove link failed", "link", link, "error", err)
			}
		}
	}
}

func configureTermios(slave *os.File, cfg Config) error {
	fd := int(slave.Fd())
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("serial: get termios: %w", err)
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP |
		unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF | unix.IXANY
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.CSTOPB
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL
	t.Cflag = (t.Cflag &^ unix.CBAUD) | baudFlag(cfg.Baud)
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		return fmt.Errorf("serial: set raw termios: %w", err)
	}
	return nil
}

func baudFlag(baud int) uint32 {
	switch baud {
	case 1200:
		return unix.B1200
	case 2400:
		return unix.B2400
	case 4800:
		return unix.B4800
	case 19200:
		return unix.B19200
	case 38400:
		return unix.B38400
	case 57600:
		return unix.B57600
	case 115200:
		return unix.B115200
	default:
		return unix.B9600
	}
}

func (p *Port) Start(ctx context.Context) error {
	if !p.started.CompareAndSwap(false, true) {
		return nil
	}
	p.ctx, p.cancel = context.WithCancel(ctx)
	p.wg.Add(2)
	go p.readLoop()
	go p.writeLoop()
	p.emit(Event{Time: time.Now(), Kind: EventOpen})
	return nil
}

func (p *Port) Events() <-chan Event { return p.events }
func (p *Port) LinkPath() string     { return p.linkPath }
func (p *Port) PortLinkPath() string { return p.portLinkPath }
func (p *Port) PortName() string     { return p.cfg.PortName }
func (p *Port) SlavePath() string    { return p.slavePath }
func (p *Port) Config() Config       { return p.cfg }

func (p *Port) Send(ctx context.Context, req SendRequest) Result {
	start := time.Now()
	if !p.started.Load() {
		return Result{Status: StatusFailed, TotalBytes: len(req.Data), Duration: time.Since(start), Err: ErrNotRunning}
	}
	data := append([]byte(nil), req.Data...)
	op := sendOp{
		req:  SendRequest{BarcodeID: req.BarcodeID, Data: data, PayloadLen: req.PayloadLen},
		resp: make(chan Result, 1),
	}
	select {
	case p.sendCh <- op:
	case <-ctx.Done():
		return Result{Status: StatusFailed, TotalBytes: len(data), Duration: time.Since(start), Err: ctx.Err()}
	case <-p.ctx.Done():
		return Result{Status: StatusFailed, TotalBytes: len(data), Duration: time.Since(start), Err: ErrClosed}
	}
	select {
	case res := <-op.resp:
		return res
	case <-ctx.Done():
		return Result{Status: StatusFailed, TotalBytes: len(data), Duration: time.Since(start), Err: ctx.Err()}
	case <-p.ctx.Done():
		return Result{Status: StatusFailed, TotalBytes: len(data), Duration: time.Since(start), Err: ErrClosed}
	}
}

func (p *Port) writeLoop() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			return
		case op := <-p.sendCh:
			op.resp <- p.write(op.req)
		}
	}
}

func (p *Port) write(req SendRequest) Result {
	start := time.Now()
	if len(req.Data) == 0 {
		res := Result{Status: StatusOK, TotalBytes: 0, Duration: time.Since(start)}
		p.emitTX(req, res)
		return res
	}
	deadline := start.Add(p.cfg.WriteTimeout)
	written := 0
	var werr error
	for written < len(req.Data) {
		n, err := p.writeChunk(req.Data[written:], deadline)
		written += n
		if err != nil {
			werr = err
			break
		}
		if n == 0 {
			werr = io.ErrNoProgress
			break
		}
	}
	status := StatusOK
	switch {
	case written == len(req.Data) && werr == nil:
		status = StatusOK
		p.setDisconnected(false)
	case written > 0:
		status = StatusPartial
		werr = partialError(written, len(req.Data), werr)
	default:
		if errors.Is(werr, ErrNoClient) {
			status = StatusNoClient
		} else {
			status = StatusFailed
		}
	}
	res := Result{Status: status, BytesWritten: written, TotalBytes: len(req.Data), Duration: time.Since(start), Err: werr}
	p.emitTX(req, res)
	return res
}

func (p *Port) writeChunk(data []byte, deadline time.Time) (int, error) {
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, ErrTimeout
		}
		ms := int(remaining / time.Millisecond)
		if ms < 1 {
			ms = 1
		}
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLOUT}}
		n, err := unix.Poll(fds, ms)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EBADF) {
				return 0, ErrClosed
			}
			return 0, err
		}
		if n == 0 {
			return 0, ErrTimeout
		}
		if fds[0].Revents&unix.POLLNVAL != 0 {
			return 0, ErrClosed
		}
		nw, werr := unix.Write(p.fd, data)
		if nw > 0 {
			return nw, werr
		}
		if werr == nil {
			return 0, io.ErrNoProgress
		}
		if errors.Is(werr, unix.EAGAIN) || errors.Is(werr, unix.EINTR) {
			continue
		}
		if errors.Is(werr, unix.EIO) || errors.Is(werr, unix.EPIPE) {
			return 0, ErrNoClient
		}
		return 0, werr
	}
}

func (p *Port) readLoop() {
	defer p.wg.Done()
	buf := make([]byte, 8192)
	for {
		select {
		case <-p.ctx.Done():
			return
		default:
		}
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 200)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EBADF) || errors.Is(err, unix.EINVAL) {
				return
			}
			p.emit(Event{Time: time.Now(), Kind: EventError, Err: err})
			p.sleepBackoff()
			continue
		}
		if n == 0 {
			continue
		}
		rev := fds[0].Revents
		if rev&unix.POLLNVAL != 0 {
			return
		}
		if rev&unix.POLLIN != 0 {
			nr, rerr := unix.Read(p.fd, buf)
			if nr > 0 {
				data := append([]byte(nil), buf[:nr]...)
				p.setDisconnected(false)
				p.emit(Event{Time: time.Now(), Kind: EventRX, Data: data})
			}
			if rerr != nil {
				if p.handleReadError(rerr) {
					return
				}
			}
			continue
		}
		if rev&(unix.POLLHUP|unix.POLLERR) != 0 {
			nr, rerr := unix.Read(p.fd, buf)
			if nr > 0 {
				data := append([]byte(nil), buf[:nr]...)
				p.setDisconnected(false)
				p.emit(Event{Time: time.Now(), Kind: EventRX, Data: data})
			}
			if rerr != nil {
				if p.handleReadError(rerr) {
					return
				}
			} else {
				p.sleepBackoff()
			}
		}
	}
}

func (p *Port) handleReadError(err error) bool {
	switch {
	case errors.Is(err, unix.EIO), errors.Is(err, unix.EPIPE):
		p.setDisconnected(true)
		p.sleepBackoff()
	case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EINTR):
		// retry immediately
	case errors.Is(err, unix.EBADF), errors.Is(err, unix.EINVAL):
		return true
	default:
		p.emit(Event{Time: time.Now(), Kind: EventError, Err: err})
		p.sleepBackoff()
	}
	return false
}

func (p *Port) sleepBackoff() {
	if p.cfg.ReadBackoff <= 0 {
		return
	}
	select {
	case <-time.After(p.cfg.ReadBackoff):
	case <-p.ctx.Done():
	}
}

func (p *Port) setDisconnected(v bool) {
	p.stateMu.Lock()
	was := p.disconnected
	p.disconnected = v
	p.stateMu.Unlock()
	if v && !was {
		p.emit(Event{Time: time.Now(), Kind: EventDisconnect})
		p.log.Info("client disconnected")
	} else if !v && was {
		p.log.Info("client reconnected")
	}
}

func (p *Port) emitTX(req SendRequest, res Result) {
	data := append([]byte(nil), req.Data...)
	p.emit(Event{
		Time:       time.Now(),
		Kind:       EventTX,
		BarcodeID:  req.BarcodeID,
		Data:       data,
		PayloadLen: req.PayloadLen,
		Status:     res.Status,
		Err:        res.Err,
	})
}

func (p *Port) emit(ev Event) {
	select {
	case p.events <- ev:
	default:
		if p.log != nil {
			p.log.Warn("serial event dropped", "kind", ev.Kind)
		}
	}
}

func (p *Port) Close() error {
	var err error
	p.closeOnce.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
		if p.master != nil {
			_ = p.master.Close()
		}
		p.wg.Wait()
		p.removeOwnLink()
		releaseLock(p.lockFile)
		if p.started.Load() {
			p.emit(Event{Time: time.Now(), Kind: EventClose})
		}
		close(p.events)
		p.log.Info("pty closed")
	})
	return err
}
