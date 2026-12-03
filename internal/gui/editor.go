package gui

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"eanscanner/internal/barcode"
	"eanscanner/internal/profiles"
	"eanscanner/internal/protocol"
)

func (g *GUI) showEditor(existing *barcode.Barcode) {
	cfg := g.svc.Config()
	name := widget.NewEntry()
	name.SetPlaceHolder(g.tr("barcode.name"))
	description := widget.NewEntry()
	description.SetPlaceHolder(g.tr("barcode.description"))

	typeSel := widget.NewSelect([]string{
		string(barcode.TypeEAN8), string(barcode.TypeEAN13),
		string(barcode.TypeDataMatrix), string(barcode.TypeGS1DataMatrix),
	}, nil)
	payloadMode := widget.NewSelect([]string{g.tr("settings.text"), g.tr("settings.hex")}, nil)
	payload := widget.NewMultiLineEntry()
	payload.Wrapping = fyne.TextWrapWord
	payload.SetPlaceHolder(g.tr("barcode.payload"))

	gtin := widget.NewEntry()
	gtin.SetPlaceHolder(g.tr("editor.gtin"))
	serial := widget.NewEntry()
	serial.SetPlaceHolder(g.tr("editor.serial"))
	ai91 := widget.NewEntry()
	ai91.SetPlaceHolder(g.tr("editor.ai91"))
	ai92 := widget.NewEntry()
	ai92.SetPlaceHolder(g.tr("editor.ai92"))
	additional := widget.NewMultiLineEntry()
	additional.SetPlaceHolder(g.tr("editor.additional"))

	preview := widget.NewLabel("")
	preview.Wrapping = fyne.TextWrapWord

	var d *dialog.CustomDialog

	typeOf := func() barcode.Type {
		t, err := barcode.ParseType(typeSel.Selected)
		if err != nil {
			return barcode.TypeDataMatrix
		}
		return t
	}
	getPayload := func() ([]byte, error) {
		if payloadMode.Selected == g.tr("settings.hex") {
			return protocol.ParseHex(payload.Text)
		}
		return []byte(payload.Text), nil
	}
	setPayload := func(data []byte, forceHex bool) {
		if forceHex || !utf8.Valid(data) {
			payloadMode.SetSelected(g.tr("settings.hex"))
			payload.SetText(protocol.Hex(data))
		} else {
			payloadMode.SetSelected(g.tr("settings.text"))
			payload.SetText(string(data))
		}
	}

	renderPreview := func() {
		data, err := getPayload()
		if err != nil {
			preview.SetText(err.Error())
			return
		}
		term, _ := protocol.ParseTerminator(cfg.Protocol.Terminator)
		wire := protocol.Build(data, typeOf(), protocol.Options{
			Prefix:     cfg.Protocol.Prefix,
			Suffix:     cfg.Protocol.Suffix,
			Terminator: term,
			AIM:        cfg.Protocol.AIM,
		})
		issues := g.svc.Validate(barcode.Barcode{Type: typeOf(), Payload: data})
		text := fmt.Sprintf("%s: %d B\nPayload HEX: %s\nPayload ASCII: %s\n\n%s:\n%s\n",
			g.tr("editor.length"), len(data), protocol.Hex(data), protocol.ASCII(data),
			g.tr("editor.wire"), protocol.Hex(wire))
		if len(issues) == 0 {
			text += g.tr("editor.valid")
		} else {
			text += g.tr("editor.invalid") + "\n"
			for _, issue := range issues {
				text += "• " + issue.Error() + "\n"
			}
		}
		preview.SetText(text)
	}

	if existing != nil {
		name.SetText(existing.Name)
		description.SetText(existing.Description)
		typeSel.SetSelected(string(existing.Type))
		if utf8.Valid(existing.Payload) {
			payloadMode.SetSelected(g.tr("settings.text"))
			payload.SetText(string(existing.Payload))
		} else {
			payloadMode.SetSelected(g.tr("settings.hex"))
			payload.SetText(protocol.Hex(existing.Payload))
		}
	} else {
		typeSel.SetSelected(string(barcode.TypeDataMatrix))
		payloadMode.SetSelected(g.tr("settings.text"))
	}

	typeSel.OnChanged = func(string) { renderPreview() }
	payload.OnChanged = func(string) { renderPreview() }
	payloadMode.OnChanged = func(selected string) {
		if selected == g.tr("settings.hex") {
			payload.SetText(protocol.Hex([]byte(payload.Text)))
		} else {
			b, err := protocol.ParseHex(payload.Text)
			if err != nil || !utf8.Valid(b) {
				if err == nil {
					err = fmt.Errorf("%s", g.tr("error.utf8"))
				}
				g.showError(err)
				payloadMode.SetSelected(g.tr("settings.hex"))
				return
			}
			payload.SetText(string(b))
		}
		renderPreview()
	}
	for _, e := range []*widget.Entry{gtin, serial, ai91, ai92} {
		e.OnChanged = func(string) { renderPreview() }
	}

	structured := container.NewVBox(
		widget.NewLabel(g.tr("editor.structured")),
		gtin, serial, ai91, ai92, additional,
	)
	buildBtn := widget.NewButton(g.tr("editor.build"), func() {
		fields := make([]profiles.Field, 0, 6)
		add := func(ai, value string) {
			value = strings.TrimSpace(value)
			if value != "" {
				fields = append(fields, profiles.Field{AI: ai, Value: []byte(value)})
			}
		}
		add("01", gtin.Text)
		add("21", serial.Text)
		add("91", ai91.Text)
		add("92", ai92.Text)
		for _, line := range strings.Split(additional.Text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			idx := strings.IndexAny(line, "=:")
			if idx < 0 {
				g.showError(fmt.Errorf("%s: %q", g.tr("error.ai_format"), line))
				return
			}
			kind := strings.TrimSpace(line[:idx])
			value := line[idx+1:]
			if strings.TrimSpace(value) == "" {
				g.showError(fmt.Errorf("%s: %s", g.tr("error.ai_empty"), kind))
				return
			}
			fields = append(fields, profiles.Field{AI: kind, Value: []byte(value)})
		}
		if prof := g.svc.GS1Profile(); prof != nil {
			rank := make(map[string]int, len(prof.AIs))
			for i, ai := range prof.AIs {
				rank[ai.AI] = i
			}
			sort.SliceStable(fields, func(i, j int) bool {
				ri, iok := rank[fields[i].AI]
				rj, jok := rank[fields[j].AI]
				if iok && jok {
					return ri < rj
				}
				return iok && !jok
			})
		}
		data, err := profiles.BuildFields(fields, g.svc.GS1Profile())
		if err != nil {
			g.showError(err)
			return
		}
		setPayload(data, true)
		renderPreview()
	})
	insertGS := widget.NewButton(g.tr("editor.insert_gs"), func() {
		payloadMode.SetSelected(g.tr("settings.hex"))
		text := strings.TrimSpace(payload.Text)
		if text == "" {
			payload.SetText("1D")
		} else {
			payload.SetText(text + " 1D")
		}
		renderPreview()
	})
	convertEsc := widget.NewButton(g.tr("editor.convert_esc"), func() {
		data, err := getPayload()
		if err != nil {
			g.showError(err)
			return
		}
		data = strings.ReplaceAll(string(data), `\x1D`, string([]byte{0x1d}))
		data = strings.ReplaceAll(data, `<GS>`, string([]byte{0x1d}))
		setPayload([]byte(data), true)
		renderPreview()
	})
	structured.Add(buildBtn)
	structured.Add(container.NewHBox(insertGS, convertEsc))

	typeVisibility := func() {
		if typeOf().IsDataMatrix() {
			structured.Show()
		} else {
			structured.Hide()
		}
		structured.Refresh()
		renderPreview()
	}
	typeSel.OnChanged = func(string) { typeVisibility() }
	typeVisibility()

	save := widget.NewButton(g.tr("barcode.save"), func() {
		data, err := getPayload()
		if err != nil {
			g.showError(err)
			return
		}
		b := barcode.Barcode{
			Name:        strings.TrimSpace(name.Text),
			Type:        typeOf(),
			Payload:     append([]byte(nil), data...),
			Description: strings.TrimSpace(description.Text),
		}
		if existing != nil {
			b.ID = existing.ID
			b.ProfileID = existing.ProfileID
		}
		if cfg.Validation.Mode == "strict" {
			for _, issue := range g.svc.Validate(b) {
				if issue.Severity == profiles.SeverityError {
					g.showError(fmt.Errorf("%s: %s", g.tr("editor.invalid"), issue.Error()))
					return
				}
			}
		}
		if existing == nil {
			if _, err := g.svc.AddBarcode(b); err != nil {
				g.showError(err)
				return
			}
		} else if err := g.svc.UpdateBarcode(b); err != nil {
			g.showError(err)
			return
		}
		g.refreshBarcodes()
		renderPreview()
		if d != nil {
			d.Hide()
		}
	})
	cancel := widget.NewButton(g.tr("barcode.cancel"), func() {})

	form := widget.NewForm(
		widget.NewFormItem(g.tr("barcode.name"), name),
		widget.NewFormItem(g.tr("barcode.type"), typeSel),
		widget.NewFormItem(g.tr("barcode.description"), description),
		widget.NewFormItem(g.tr("settings.input"), payloadMode),
		widget.NewFormItem(g.tr("barcode.payload"), payload),
	)
	content := container.NewVBox(
		form,
		widget.NewSeparator(),
		structured,
		widget.NewSeparator(),
		widget.NewLabelWithStyle(g.tr("editor.preview"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		preview,
	)
	buttons := container.NewHBox(save, cancel)
	root := container.NewBorder(nil, buttons, nil, nil, container.NewScroll(content))
	d = dialog.NewCustom(g.tr("editor.title"), g.tr("common.close"), root, g.win)
	cancel.OnTapped = func() { d.Hide() }
	d.Show()
	d.Resize(fyne.NewSize(820, 720))
	renderPreview()
}
