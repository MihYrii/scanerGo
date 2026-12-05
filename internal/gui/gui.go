package gui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	coreapp "eanscanner/internal/app"
)

type GUI struct {
	fyneApp fyne.App
	win     fyne.Window
	svc     *coreapp.App

	portSelect *widget.Select
	portStatus *widget.Label
	slaveLabel *widget.Label

	queueEntry   *widget.Entry
	termSelect   *widget.Select
	aimCheck     *widget.Check
	convertCheck *widget.Check
	delaySingle  *widget.Select
	delayBatch   *widget.Select

	status   *widget.Label
	progress *widget.ProgressBar

	batchMu      sync.Mutex
	batchCancel  context.CancelFunc
	batchRunning bool

	done      chan struct{}
	closeOnce sync.Once
}

func New(svc *coreapp.App) *GUI {
	a := fyneapp.NewWithID("eanscanner-serial")
	g := &GUI{
		fyneApp: a,
		svc:     svc,
		done:    make(chan struct{}),
	}
	g.win = a.NewWindow("EANScannerEmu Serial")
	g.win.Resize(fyne.NewSize(1080, 680))
	g.build()
	g.win.SetCloseIntercept(func() { g.shutdown() })
	return g
}

func (g *GUI) Run() { g.win.ShowAndRun() }

func (g *GUI) Quit() { g.fyneApp.Quit() }

func (g *GUI) shutdown() {
	g.closeOnce.Do(func() {
		close(g.done)
		g.stopBatch()
		_ = g.svc.Close()
		g.fyneApp.Quit()
	})
}

func (g *GUI) build() {
	cfg := g.svc.Config()

	g.portSelect = widget.NewSelect(g.svc.Ports(), g.onPortSelected)
	g.portStatus = widget.NewLabel("")
	g.slaveLabel = widget.NewLabel("Slave: " + g.svc.SlavePath())
	refreshPorts := widget.NewButton("Обновить порты", g.refreshPorts)

	queueTitle := widget.NewLabelWithStyle("Очередь (одна строка = один код)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	g.queueEntry = widget.NewMultiLineEntry()
	g.queueEntry.SetText(g.svc.Queue())

	saveQueue := widget.NewButton("Считать (сохранить очередь)", g.saveQueue)
	clearQueue := widget.NewButton("Очистить очередь", g.clearQueue)

	g.termSelect = widget.NewSelect([]string{"None", "CR", "LF", "CRLF"}, nil)
	g.termSelect.SetSelected(termLabel(cfg.Terminator))
	g.aimCheck = widget.NewCheck("Добавлять ]d2 для GS1 Data Matrix", nil)
	g.aimCheck.SetChecked(cfg.AIM)
	g.convertCheck = widget.NewCheck("Преобразовывать [GS] / <GS> / \\x1D в 0x1D", nil)
	g.convertCheck.SetChecked(cfg.ConvertGS)
	g.delaySingle = widget.NewSelect(delayOptions(), nil)
	g.delaySingle.SetSelected(secondsLabel(cfg.DelaySingleSec))
	g.delayBatch = widget.NewSelect(delayOptions(), nil)
	g.delayBatch.SetSelected(secondsLabel(cfg.DelayBatchSec))
	saveSettings := widget.NewButton("Сохранить настройки", g.saveSettings)

	g.status = widget.NewLabel("")
	g.progress = widget.NewProgressBar()

	scanOne := widget.NewButton("Сканировать один", g.scanOne)
	scanAll := widget.NewButton("Сканировать все", g.scanAll)
	stop := widget.NewButton("Стоп", g.stopBatch)

	left := container.NewVBox(
		widget.NewLabelWithStyle("Порт", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		g.portSelect,
		refreshPorts,
		g.portStatus,
		g.slaveLabel,
		widget.NewSeparator(),
		scanOne, g.delaySingle,
		scanAll, g.delayBatch,
		stop,
		g.progress,
		g.status,
	)

	right := container.NewVBox(
		queueTitle,
		g.queueEntry,
		saveQueue, clearQueue,
		widget.NewSeparator(),
		g.termSelect,
		g.aimCheck,
		g.convertCheck,
		saveSettings,
	)

	split := container.NewHSplit(left, right)
	g.win.SetContent(split)

	g.restorePortSelection()
}

func (g *GUI) restorePortSelection() {
	target := g.svc.Config().TargetPort
	ports := g.svc.Ports()
	for _, p := range ports {
		if p == target {
			g.portSelect.SetSelected(target)
			g.onPortSelected(target)
			return
		}
	}
	if len(ports) > 0 {
		g.portSelect.SetSelected(ports[0])
		g.onPortSelected(ports[0])
	}
}

func (g *GUI) refreshPorts() {
	ports := g.svc.Ports()
	g.portSelect.Options = ports
	g.portSelect.Refresh()
	g.slaveLabel.SetText("Slave: " + g.svc.SlavePath())
	if len(ports) > 0 {
		g.portSelect.SetSelected(ports[0])
		g.onPortSelected(ports[0])
	}
}

func (g *GUI) onPortSelected(path string) {
	if path == "" {
		return
	}
	cfg := g.svc.Config()
	cfg.TargetPort = path
	_ = g.svc.SaveConfig(cfg)
	ok, msg := g.svc.VerifyPort(path)
	_ = ok
	g.portStatus.SetText(msg)
}

func (g *GUI) saveQueue() {
	text := g.queueEntry.Text
	if err := g.svc.SetQueue(text); err != nil {
		g.showError(err)
		return
	}
	g.status.SetText(fmt.Sprintf("Очередь сохранена: %d строк", len(coreapp.SplitLines(text))))
}

func (g *GUI) clearQueue() {
	dialog.NewConfirm("Очистить очередь", "Удалить все коды из очереди?", func(ok bool) {
		if !ok {
			return
		}
		g.queueEntry.SetText("")
		if err := g.svc.SetQueue(""); err != nil {
			g.showError(err)
			return
		}
		g.status.SetText("Очередь очищена")
	}, g.win).Show()
}

func (g *GUI) saveSettings() {
	cfg := g.svc.Config()
	cfg.Terminator = termValue(g.termSelect.Selected)
	cfg.AIM = g.aimCheck.Checked
	cfg.ConvertGS = g.convertCheck.Checked
	cfg.DelaySingleSec = secondsValue(g.delaySingle.Selected)
	cfg.DelayBatchSec = secondsValue(g.delayBatch.Selected)
	if err := g.svc.SaveConfig(cfg); err != nil {
		g.showError(err)
		return
	}
	g.status.SetText("Настройки сохранены")
}

func (g *GUI) scanOne() {
	g.batchMu.Lock()
	if g.batchRunning {
		g.batchMu.Unlock()
		g.status.SetText("Уже идёт отправка")
		return
	}
	g.batchRunning = true
	ctx, cancel := context.WithCancel(context.Background())
	g.batchCancel = cancel
	g.batchMu.Unlock()

	lines := g.svc.Lines()
	if len(lines) == 0 {
		g.finishBatch()
		g.status.SetText("Очередь пуста")
		return
	}
	last := lines[len(lines)-1]
	delay := secondsValue(g.delaySingle.Selected)

	go func() {
		if err := waitCtx(ctx, delay); err != nil {
			fyne.Do(func() {
				g.finishBatch()
				g.status.SetText("Отменено")
			})
			return
		}
		res, err := g.svc.SendLine(ctx, last)
		fyne.Do(func() {
			g.finishBatch()
			g.status.SetText(g.resultText(res, err))
		})
	}()
}

func (g *GUI) scanAll() {
	g.batchMu.Lock()
	if g.batchRunning {
		g.batchMu.Unlock()
		g.status.SetText("Уже идёт отправка")
		return
	}
	g.batchRunning = true
	ctx, cancel := context.WithCancel(context.Background())
	g.batchCancel = cancel
	g.batchMu.Unlock()

	lines := g.svc.Lines()
	if len(lines) == 0 {
		g.finishBatch()
		g.status.SetText("Очередь пуста")
		return
	}
	delay := secondsValue(g.delayBatch.Selected)
	g.progress.SetValue(0)

	go func() {
		err := g.svc.SendQueue(ctx, lines, delay, func(p coreapp.Progress) {
			fyne.Do(func() {
				g.progress.SetValue(float64(p.Index) / float64(p.Total))
				if p.Err != nil {
					g.status.SetText(fmt.Sprintf("%d/%d: %v", p.Index, p.Total, p.Err))
				} else {
					g.status.SetText(fmt.Sprintf("%d/%d: %s (%d байт)", p.Index, p.Total, p.Res.Status, p.Res.BytesWritten))
				}
			})
		})
		fyne.Do(func() {
			g.finishBatch()
			if err != nil {
				g.status.SetText("Пакет остановлен")
			} else {
				g.progress.SetValue(1)
				g.status.SetText("Пакет завершён")
			}
		})
	}()
}

func (g *GUI) stopBatch() {
	g.batchMu.Lock()
	cancel := g.batchCancel
	g.batchMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (g *GUI) finishBatch() {
	g.batchMu.Lock()
	if g.batchCancel != nil {
		g.batchCancel()
	}
	g.batchCancel = nil
	g.batchRunning = false
	g.batchMu.Unlock()
}

func (g *GUI) resultText(res coreapp.Result, err error) string {
	if err != nil && res.Status == "" {
		return "Ошибка: " + err.Error()
	}
	switch res.Status {
	case coreapp.StatusOK:
		return fmt.Sprintf("Передано: %d байт", res.BytesWritten)
	case coreapp.StatusPartial:
		return fmt.Sprintf("Частично: %d/%d байт", res.BytesWritten, res.TotalBytes)
	case coreapp.StatusNoClient:
		return "Нет клиента (порт не открыт целевой программой)"
	default:
		if err != nil {
			return "Ошибка: " + err.Error()
		}
		return fmt.Sprintf("Статус: %s", res.Status)
	}
}

func (g *GUI) showError(err error) {
	dialog.ShowError(err, g.win)
}

func waitCtx(ctx context.Context, seconds int) error {
	if seconds <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(seconds) * time.Second):
		return nil
	}
}

func delayOptions() []string {
	out := make([]string, 0, 61)
	for i := 0; i <= 60; i++ {
		out = append(out, secondsLabel(i))
	}
	return out
}

func secondsLabel(sec int) string { return fmt.Sprintf("%d с", sec) }

func secondsValue(label string) int {
	fields := strings.Fields(label)
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0
	}
	return n
}

func termLabel(v string) string {
	switch v {
	case "cr":
		return "CR"
	case "lf":
		return "LF"
	case "crlf":
		return "CRLF"
	default:
		return "None"
	}
}

func termValue(label string) string {
	switch label {
	case "CR":
		return "cr"
	case "LF":
		return "lf"
	case "CRLF":
		return "crlf"
	default:
		return "none"
	}
}
