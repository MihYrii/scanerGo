package gui

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	coreapp "eanscanner/internal/app"
	"eanscanner/internal/barcode"
	"eanscanner/internal/gui/i18n"
	"eanscanner/internal/profiles"
	"eanscanner/internal/protocol"
)

type monitorEntry struct {
	Time time.Time
	Kind coreapp.EventKind
	ID   string
	Data []byte
	Len  int
	Stat coreapp.Status
	Err  error
}

type GUI struct {
	fyneApp fyne.App
	win     fyne.Window
	svc     *coreapp.App
	lang    i18n.Lang

	tabs *container.AppTabs

	items      []barcode.Barcode
	selectedID string
	list       *widget.List
	details    *widget.Label

	portStatus  *widget.Label
	clientState *widget.Label

	batchBar     *widget.ProgressBar
	batchLabel   *widget.Label
	batchCtrl    *coreapp.BatchControl
	batchRunning bool

	monitor        *widget.TextGrid
	monitorMode    string
	monitorMu      sync.Mutex
	monitorEntries []monitorEntry
	monitorPending atomic.Bool
	lastEvent      monitorEntry

	profiles       []profiles.Profile
	profileList    *widget.List
	profileID      string
	profileDetails *widget.Label

	done      chan struct{}
	closeOnce sync.Once
}

func New(svc *coreapp.App) *GUI {
	a := fyneapp.NewWithID("eanscanner-serial")
	g := &GUI{
		fyneApp:     a,
		svc:         svc,
		lang:        i18n.Parse(svc.Config().Language),
		monitorMode: "hex",
		done:        make(chan struct{}),
	}
	g.win = a.NewWindow(i18n.T(g.lang, "app.title"))
	g.win.Resize(fyne.NewSize(1120, 780))
	g.items = svc.Barcodes()
	g.profiles = svc.Profiles()
	g.build()
	g.win.SetCloseIntercept(func() { g.shutdown() })
	go g.listen()
	go g.monitorLoop()
	return g
}

func (g *GUI) Run() { g.win.ShowAndRun() }

func (g *GUI) Quit() { g.fyneApp.Quit() }

func (g *GUI) shutdown() {
	g.closeOnce.Do(func() {
		close(g.done)
		if g.batchCtrl != nil {
			g.batchCtrl.Stop()
		}
		_ = g.svc.Close()
		g.fyneApp.Quit()
	})
}

func (g *GUI) tr(key string) string { return i18n.T(g.lang, key) }

func (g *GUI) build() {
	g.tabs = container.NewAppTabs(
		container.NewTabItem(g.tr("tab.scanner"), g.buildScannerTab()),
		container.NewTabItem(g.tr("tab.settings"), g.buildSettingsTab()),
		container.NewTabItem(g.tr("tab.monitor"), g.buildMonitorTab()),
		container.NewTabItem(g.tr("tab.profiles"), g.buildProfilesTab()),
	)
	g.win.SetContent(g.tabs)
}

func (g *GUI) buildScannerTab() fyne.CanvasObject {
	g.portStatus = widget.NewLabel(g.tr("port.waiting"))
	g.clientState = widget.NewLabel(g.tr("port.waiting"))
	header := container.NewVBox(
		widget.NewLabelWithStyle(g.tr("port.status"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(g.portStatus, g.clientState),
		widget.NewLabel(g.tr("port.path")+": "+g.svc.LinkPath()),
		widget.NewSeparator(),
	)

	g.list = widget.NewList(
		func() int { return len(g.items) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, o fyne.CanvasObject) {
			if id < 0 || id >= len(g.items) {
				return
			}
			b := g.items[id]
			o.(*widget.Label).SetText(fmt.Sprintf("%s  [%s]  %d B", b.Name, b.Type, len(b.Payload)))
		},
	)
	g.list.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(g.items) {
			return
		}
		g.selectedID = g.items[id].ID
		g.showDetails(g.items[id])
	}
	g.list.OnUnselected = func(widget.ListItemID) {
		g.selectedID = ""
		g.details.SetText(g.tr("barcode.none"))
	}

	g.details = widget.NewLabel(g.tr("barcode.none"))
	g.details.Wrapping = fyne.TextWrapWord
	split := container.NewHSplit(g.list, container.NewPadded(g.details))

	buttons := container.NewGridWithColumns(3,
		widget.NewButton(g.tr("barcode.add"), func() { g.showEditor(nil) }),
		widget.NewButton(g.tr("barcode.edit"), g.editSelected),
		widget.NewButton(g.tr("barcode.delete"), g.deleteSelected),
		widget.NewButton(g.tr("barcode.copy"), g.copySelected),
		widget.NewButton(g.tr("barcode.send"), g.sendSelected),
		widget.NewButton(g.tr("barcode.send_all"), g.sendAll),
		widget.NewButton(g.tr("import.txt"), func() { g.showImportDialog(false) }),
		widget.NewButton(g.tr("import.csv"), func() { g.showImportDialog(true) }),
		widget.NewButton(g.tr("barcode.export"), g.exportBarcodes),
	)
	clearBtn := widget.NewButton(g.tr("barcode.clear"), g.clearBarcodes)

	g.batchBar = widget.NewProgressBar()
	g.batchLabel = widget.NewLabel("")
	batchButtons := container.NewHBox(
		widget.NewButton(g.tr("batch.pause"), g.pauseBatch),
		widget.NewButton(g.tr("batch.resume"), g.resumeBatch),
		widget.NewButton(g.tr("batch.stop"), g.stopBatch),
	)
	batchBox := container.NewVBox(
		widget.NewLabelWithStyle(g.tr("batch.progress"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		g.batchBar,
		g.batchLabel,
		batchButtons,
	)
	bottom := container.NewVBox(buttons, clearBtn, widget.NewSeparator(), batchBox)
	return container.NewBorder(header, container.NewPadded(bottom), nil, nil, split)
}

func (g *GUI) buildMonitorTab() fyne.CanvasObject {
	g.monitor = widget.NewTextGrid()
	scroll := container.NewScroll(g.monitor)
	mode := widget.NewSelect([]string{g.tr("monitor.hex"), g.tr("monitor.ascii")}, func(s string) {
		if s == g.tr("monitor.ascii") {
			g.monitorMode = "ascii"
		} else {
			g.monitorMode = "hex"
		}
		g.refreshMonitor()
	})
	mode.SetSelected(g.tr("monitor.hex"))
	clear := widget.NewButton(g.tr("monitor.clear"), func() {
		g.monitorMu.Lock()
		g.monitorEntries = nil
		g.monitorMu.Unlock()
		g.refreshMonitor()
	})
	top := container.NewHBox(
		widget.NewLabelWithStyle(g.tr("monitor.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		mode, clear,
	)
	g.refreshMonitor()
	return container.NewBorder(top, nil, nil, nil, scroll)
}

func (g *GUI) buildProfilesTab() fyne.CanvasObject {
	g.profileList = widget.NewList(
		func() int { return len(g.profiles) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, o fyne.CanvasObject) {
			if id < 0 || id >= len(g.profiles) {
				return
			}
			p := g.profiles[id]
			o.(*widget.Label).SetText(fmt.Sprintf("%s  [%s]  v%s", p.Name, p.Kind, p.Version))
		},
	)
	g.profileList.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(g.profiles) {
			return
		}
		g.profileID = g.profiles[id].ID
		g.profileDetails.SetText(g.profileText(g.profiles[id]))
	}
	g.profileDetails = widget.NewLabel(g.tr("profiles.empty"))
	g.profileDetails.Wrapping = fyne.TextWrapWord
	buttons := container.NewHBox(
		widget.NewButton(g.tr("profiles.import"), g.importProfile),
		widget.NewButton(g.tr("profiles.export"), g.exportProfile),
		widget.NewButton(g.tr("profiles.use_gs1"), g.useProfileAsGS1),
		widget.NewButton(g.tr("profiles.use_scanner"), g.useProfileAsScanner),
	)
	top := container.NewVBox(
		widget.NewLabelWithStyle(g.tr("profiles.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		buttons,
		widget.NewSeparator(),
	)
	return container.NewBorder(top, nil, nil, container.NewPadded(g.profileDetails), g.profileList)
}

func (g *GUI) showDetails(b barcode.Barcode) {
	issues := g.svc.Validate(b)
	text := fmt.Sprintf("%s\nID: %s\nType: %s\nPayload: %d B\nHEX: %s",
		b.Name, b.ID, b.Type, len(b.Payload), protocol.Hex(b.Payload))
	if b.Description != "" {
		text += "\n\n" + b.Description
	}
	if len(issues) > 0 {
		text += "\n\n"
		for _, issue := range issues {
			text += "• " + issue.Error() + "\n"
		}
	}
	g.details.SetText(text)
}

func (g *GUI) profileText(p profiles.Profile) string {
	text := fmt.Sprintf("%s\nID: %s\n%s: %s\n%s: %s\n%s: %s",
		p.Name, p.ID, g.tr("profiles.kind"), p.Kind,
		g.tr("profiles.version"), p.Version, g.tr("profiles.source"), p.Source)
	if p.Builtin {
		text += "\n" + g.tr("profiles.builtin")
	}
	if len(p.AIs) > 0 {
		text += "\n\nAI: "
		for i, ai := range p.AIs {
			if i > 0 {
				text += ", "
			}
			text += ai.AI
		}
	}
	return text
}

func (g *GUI) refreshBarcodes() {
	g.items = g.svc.Barcodes()
	if g.list != nil {
		g.list.Refresh()
	}
	if g.selectedID != "" {
		found := false
		for _, b := range g.items {
			if b.ID == g.selectedID {
				g.showDetails(b)
				found = true
				break
			}
		}
		if !found {
			g.selectedID = ""
			if g.details != nil {
				g.details.SetText(g.tr("barcode.none"))
			}
		}
	}
}

func (g *GUI) selectedBarcode() (barcode.Barcode, bool) {
	if g.selectedID == "" {
		return barcode.Barcode{}, false
	}
	for _, b := range g.items {
		if b.ID == g.selectedID {
			return b, true
		}
	}
	return barcode.Barcode{}, false
}

func (g *GUI) editSelected() {
	b, ok := g.selectedBarcode()
	if !ok {
		g.info(g.tr("barcode.none"))
		return
	}
	g.showEditor(&b)
}

func (g *GUI) copySelected() {
	b, ok := g.selectedBarcode()
	if !ok {
		g.info(g.tr("barcode.none"))
		return
	}
	if _, err := g.svc.CopyBarcode(b.ID); err != nil {
		g.showError(err)
		return
	}
	g.refreshBarcodes()
}

func (g *GUI) deleteSelected() {
	b, ok := g.selectedBarcode()
	if !ok {
		g.info(g.tr("barcode.none"))
		return
	}
	dialog.NewConfirm(g.tr("barcode.delete"), b.Name, func(ok bool) {
		if !ok {
			return
		}
		if err := g.svc.DeleteBarcode(b.ID); err != nil {
			g.showError(err)
			return
		}
		g.selectedID = ""
		g.refreshBarcodes()
	}, g.win).Show()
}

func (g *GUI) clearBarcodes() {
	dialog.NewConfirm(g.tr("barcode.clear"), g.tr("barcode.clear"), func(ok bool) {
		if !ok {
			return
		}
		if err := g.svc.ClearBarcodes(); err != nil {
			g.showError(err)
			return
		}
		g.selectedID = ""
		g.refreshBarcodes()
	}, g.win).Show()
}

func (g *GUI) sendSelected() {
	b, ok := g.selectedBarcode()
	if !ok {
		g.info(g.tr("barcode.none"))
		return
	}
	go func() {
		res, err := g.svc.SendBarcode(context.Background(), b.ID)
		fyne.Do(func() {
			if err != nil {
				g.showError(err)
				return
			}
			g.info(fmt.Sprintf("%s: %d/%d B (%s)", g.tr("send.written"), res.BytesWritten, res.TotalBytes, res.Status))
		})
	}()
}

func (g *GUI) sendAll() {
	if len(g.items) == 0 {
		g.info(g.tr("barcode.none"))
		return
	}
	ids := make([]string, 0, len(g.items))
	for _, b := range g.items {
		ids = append(ids, b.ID)
	}
	g.startBatch(ids)
}

func (g *GUI) startBatch(ids []string) {
	if g.batchRunning {
		return
	}
	g.batchRunning = true
	ctrl := coreapp.NewBatchControl()
	g.batchCtrl = ctrl
	delay := time.Duration(g.svc.Config().Protocol.InterScanDelayMS) * time.Millisecond
	g.batchBar.SetValue(0)
	g.batchLabel.SetText(fmt.Sprintf("0/%d", len(ids)))
	go func() {
		err := g.svc.RunBatch(context.Background(), ids, delay, ctrl, func(p coreapp.BatchProgress) {
			fyne.Do(func() {
				g.batchBar.SetValue(float64(p.Index) / float64(p.Total))
				status := string(p.Result.Status)
				if p.Err != nil {
					status = p.Err.Error()
				}
				g.batchLabel.SetText(fmt.Sprintf("%d/%d %s — %s", p.Index, p.Total, p.Name, status))
			})
		})
		fyne.Do(func() {
			g.batchRunning = false
			g.batchCtrl = nil
			if err != nil {
				g.batchLabel.SetText(fmt.Sprintf("%s: %v", g.tr("batch.stopped"), err))
			} else {
				g.batchLabel.SetText(g.tr("batch.done"))
			}
		})
	}()
}

func (g *GUI) pauseBatch() {
	if g.batchCtrl != nil {
		g.batchCtrl.Pause()
		g.batchLabel.SetText(g.tr("batch.pause"))
	}
}

func (g *GUI) resumeBatch() {
	if g.batchCtrl != nil {
		g.batchCtrl.Resume()
	}
}

func (g *GUI) stopBatch() {
	if g.batchCtrl != nil {
		g.batchCtrl.Stop()
	}
}

func (g *GUI) exportBarcodes() {
	dialog.ShowFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			g.showError(err)
			return
		}
		if w == nil {
			return
		}
		path := w.URI().Path()
		_ = w.Close()
		if err := g.svc.ExportBarcodes(path); err != nil {
			g.showError(err)
			return
		}
		g.info(g.tr("barcode.export") + ": " + path)
	}, g.win)
}

func (g *GUI) importProfile() {
	dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			g.showError(err)
			return
		}
		if r == nil {
			return
		}
		path := r.URI().Path()
		_ = r.Close()
		if err := g.svc.ImportProfile(path); err != nil {
			g.showError(err)
			return
		}
		g.profiles = g.svc.Profiles()
		if g.profileList != nil {
			g.profileList.Refresh()
		}
	}, g.win)
}

func (g *GUI) exportProfile() {
	if g.profileID == "" {
		g.info(g.tr("profiles.empty"))
		return
	}
	dialog.ShowFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			g.showError(err)
			return
		}
		if w == nil {
			return
		}
		path := w.URI().Path()
		_ = w.Close()
		if err := g.svc.ExportProfile(g.profileID, path); err != nil {
			g.showError(err)
			return
		}
		g.info(g.tr("profiles.export") + ": " + path)
	}, g.win)
}

func (g *GUI) selectedProfile() (profiles.Profile, bool) {
	for _, p := range g.profiles {
		if p.ID == g.profileID {
			return p, true
		}
	}
	return profiles.Profile{}, false
}

func (g *GUI) useProfileAsGS1() {
	p, ok := g.selectedProfile()
	if !ok {
		g.info(g.tr("profiles.empty"))
		return
	}
	if p.Kind != profiles.KindGS1 {
		g.showError(fmt.Errorf("%s: %s", g.tr("error.not_gs1"), p.ID))
		return
	}
	cfg := g.svc.Config()
	cfg.GS1ProfileID = p.ID
	if err := g.svc.SaveConfig(cfg); err != nil {
		g.showError(err)
		return
	}
	g.info(g.tr("profiles.selected") + ": " + p.Name)
}

func (g *GUI) useProfileAsScanner() {
	p, ok := g.selectedProfile()
	if !ok {
		g.info(g.tr("profiles.empty"))
		return
	}
	if p.Kind != profiles.KindScanner {
		g.showError(fmt.Errorf("%s: %s", g.tr("error.not_scanner"), p.ID))
		return
	}
	cfg := g.svc.Config()
	cfg.ScannerProfileID = p.ID
	cfg.Protocol.Prefix = append([]byte(nil), p.Prefix...)
	cfg.Protocol.Suffix = append([]byte(nil), p.Suffix...)
	if p.Terminator != "" {
		cfg.Protocol.Terminator = p.Terminator
	}
	if err := g.svc.SaveConfig(cfg); err != nil {
		g.showError(err)
		return
	}
	g.info(g.tr("profiles.selected") + ": " + p.Name)
}

func (g *GUI) listen() {
	for {
		select {
		case <-g.done:
			return
		case ev, ok := <-g.svc.Events():
			if !ok {
				return
			}
			me := monitorEntry{Time: ev.Time, Kind: ev.Kind, ID: ev.BarcodeID, Data: ev.Data, Len: ev.PayloadLen, Stat: ev.Status, Err: ev.Err}
			g.monitorMu.Lock()
			g.monitorEntries = append(g.monitorEntries, me)
			if len(g.monitorEntries) > 10000 {
				g.monitorEntries = append([]monitorEntry(nil), g.monitorEntries[len(g.monitorEntries)-10000:]...)
			}
			g.lastEvent = me
			g.monitorMu.Unlock()
			g.monitorPending.Store(true)
		}
	}
}

func (g *GUI) monitorLoop() {
	t := time.NewTicker(120 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-g.done:
			return
		case <-t.C:
			if g.monitorPending.Swap(false) {
				fyne.Do(g.refreshMonitor)
			}
		}
	}
}

func (g *GUI) refreshMonitor() {
	if g.monitor == nil {
		return
	}
	g.monitorMu.Lock()
	entries := append([]monitorEntry(nil), g.monitorEntries...)
	last := g.lastEvent
	g.monitorMu.Unlock()
	var text string
	for _, e := range entries {
		text += g.formatMonitor(e) + "\n"
	}
	if text == "" {
		text = g.tr("monitor.empty")
	}
	g.monitor.SetText(text)

	if g.portStatus == nil || g.clientState == nil {
		return
	}
	switch last.Kind {
	case coreapp.EventDisconnect:
		g.clientState.SetText(g.tr("port.disconnected"))
	case coreapp.EventTX, coreapp.EventRX:
		g.clientState.SetText(g.tr("port.connected"))
	case coreapp.EventClose:
		g.clientState.SetText(g.tr("port.disconnected"))
	default:
		if g.clientState.Text == "" {
			g.clientState.SetText(g.tr("port.waiting"))
		}
	}
	g.portStatus.SetText(g.tr("port.running"))
}

func (g *GUI) formatMonitor(e monitorEntry) string {
	dir := string(e.Kind)
	switch e.Kind {
	case coreapp.EventTX:
		dir = g.tr("monitor.tx")
	case coreapp.EventRX:
		dir = g.tr("monitor.rx")
	case coreapp.EventDisconnect:
		dir = g.tr("port.disconnected")
	case coreapp.EventError:
		dir = g.tr("monitor.error")
	}
	body := protocol.Hex(e.Data)
	if g.monitorMode == "ascii" {
		body = protocol.ASCII(e.Data)
	}
	line := fmt.Sprintf("%s %-3s id=%s len=%d status=%s %s", e.Time.Format("15:04:05.000"), dir, e.ID, len(e.Data), e.Stat, body)
	if e.Err != nil {
		line += " error=" + e.Err.Error()
	}
	return line
}

func (g *GUI) info(message string) {
	dialog.ShowInformation(g.tr("common.info"), message, g.win)
}

func (g *GUI) showError(err error) {
	dialog.ShowError(err, g.win)
}
