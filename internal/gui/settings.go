package gui

import (
	"fmt"
	"strconv"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"eanscanner/internal/gui/i18n"
	"eanscanner/internal/protocol"
)

func (g *GUI) buildSettingsTab() fyne.CanvasObject {
	cfg := g.svc.Config()

	baud := widget.NewSelect([]string{"1200", "2400", "4800", "9600", "19200", "38400", "57600", "115200"}, nil)
	baud.SetSelected(strconv.Itoa(cfg.Serial.Baud))
	dataBits := widget.NewSelect([]string{"5", "6", "7", "8"}, nil)
	dataBits.SetSelected(strconv.Itoa(cfg.Serial.DataBits))
	parity := widget.NewSelect([]string{"N", "E", "O", "M", "S"}, nil)
	parity.SetSelected(cfg.Serial.Parity)
	stopBits := widget.NewSelect([]string{"1", "2"}, nil)
	stopBits.SetSelected(strconv.Itoa(cfg.Serial.StopBits))
	flow := widget.NewSelect([]string{"none", "rtscts", "xonxoff"}, nil)
	flow.SetSelected(cfg.Serial.FlowControl)

	prefixMode, prefixEntry := g.newByteInput(cfg.Protocol.Prefix)
	suffixMode, suffixEntry := g.newByteInput(cfg.Protocol.Suffix)

	term := widget.NewSelect([]string{"None", "CR", "LF", "CRLF"}, nil)
	term.SetSelected(termLabel(cfg.Protocol.Terminator))
	aim := widget.NewCheck(g.tr("settings.aim"), nil)
	aim.SetChecked(cfg.Protocol.AIM)

	delay := widget.NewSlider(0, 10000)
	delay.Step = 100
	delay.SetValue(float64(cfg.Protocol.InterScanDelayMS))
	delayLabel := widget.NewLabel(fmt.Sprintf("%d ms", cfg.Protocol.InterScanDelayMS))
	delay.OnChanged = func(v float64) { delayLabel.SetText(fmt.Sprintf("%.0f ms", v)) }

	validation := widget.NewSelect([]string{g.tr("settings.strict"), g.tr("settings.free")}, nil)
	if cfg.Validation.Mode == "free" {
		validation.SetSelected(g.tr("settings.free"))
	} else {
		validation.SetSelected(g.tr("settings.strict"))
	}
	eanCheck := widget.NewCheck(g.tr("settings.ean_check"), nil)
	eanCheck.SetChecked(cfg.Validation.EANCheckDigit)

	lang := widget.NewSelect([]string{g.tr("lang.ru"), g.tr("lang.en")}, nil)
	if cfg.Language == "en" {
		lang.SetSelected(g.tr("lang.en"))
	} else {
		lang.SetSelected(g.tr("lang.ru"))
	}

	save := widget.NewButton(g.tr("settings.save"), func() {
		prefixBytes, err := byteInputValue(prefixMode, prefixEntry, g.tr("settings.hex"))
		if err != nil {
			g.showError(err)
			return
		}
		suffixBytes, err := byteInputValue(suffixMode, suffixEntry, g.tr("settings.hex"))
		if err != nil {
			g.showError(err)
			return
		}
		baudInt, _ := strconv.Atoi(baud.Selected)
		bitsInt, _ := strconv.Atoi(dataBits.Selected)
		stopInt, _ := strconv.Atoi(stopBits.Selected)
		cfg.Serial.Baud = baudInt
		cfg.Serial.DataBits = bitsInt
		cfg.Serial.Parity = parity.Selected
		cfg.Serial.StopBits = stopInt
		cfg.Serial.FlowControl = flow.Selected
		cfg.Protocol.Prefix = prefixBytes
		cfg.Protocol.Suffix = suffixBytes
		cfg.Protocol.Terminator = termValue(term.Selected)
		cfg.Protocol.AIM = aim.Checked
		cfg.Protocol.InterScanDelayMS = int(delay.Value)
		cfg.Validation.Mode = "strict"
		if validation.Selected == g.tr("settings.free") {
			cfg.Validation.Mode = "free"
		}
		cfg.Validation.EANCheckDigit = eanCheck.Checked
		cfg.Language = "ru"
		if lang.Selected == g.tr("lang.en") {
			cfg.Language = "en"
		}
		if err := g.svc.SaveConfig(cfg); err != nil {
			g.showError(err)
			return
		}
		if cfg.Language != string(g.lang) {
			g.lang = i18n.Parse(cfg.Language)
			g.build()
		}
		g.info(g.tr("settings.saved"))
	})
	form := widget.NewForm(
		widget.NewFormItem(g.tr("settings.serial"), widget.NewLabel(g.tr("settings.pty_note"))),
		widget.NewFormItem(g.tr("settings.baud"), baud),
		widget.NewFormItem(g.tr("settings.databits"), dataBits),
		widget.NewFormItem(g.tr("settings.parity"), parity),
		widget.NewFormItem(g.tr("settings.stopbits"), stopBits),
		widget.NewFormItem(g.tr("settings.flow"), flow),
		widget.NewFormItem(g.tr("settings.prefix"), container.NewVBox(prefixMode, prefixEntry)),
		widget.NewFormItem(g.tr("settings.suffix"), container.NewVBox(suffixMode, suffixEntry)),
		widget.NewFormItem(g.tr("settings.terminator"), term),
		widget.NewFormItem(g.tr("settings.aim"), aim),
		widget.NewFormItem(g.tr("settings.delay"), container.NewVBox(delay, delayLabel)),
		widget.NewFormItem(g.tr("settings.validation"), validation),
		widget.NewFormItem("", eanCheck),
		widget.NewFormItem(g.tr("settings.language"), lang),
		widget.NewFormItem("", save),
	)
	return container.NewScroll(container.NewPadded(form))
}

func (g *GUI) newByteInput(data []byte) (*widget.Select, *widget.Entry) {
	mode := widget.NewSelect([]string{g.tr("settings.text"), g.tr("settings.hex")}, nil)
	entry := widget.NewMultiLineEntry()
	entry.Wrapping = fyne.TextWrapWord
	if utf8.Valid(data) {
		mode.SetSelected(g.tr("settings.text"))
		entry.SetText(string(data))
	} else {
		mode.SetSelected(g.tr("settings.hex"))
		entry.SetText(protocol.Hex(data))
	}
	mode.OnChanged = func(selected string) {
		if selected == g.tr("settings.hex") {
			entry.SetText(protocol.Hex([]byte(entry.Text)))
			return
		}
		b, err := protocol.ParseHex(entry.Text)
		if err != nil {
			g.showError(err)
			mode.SetSelected(g.tr("settings.hex"))
			return
		}
		if !utf8.Valid(b) {
			g.showError(fmt.Errorf("%s", g.tr("error.utf8")))
			mode.SetSelected(g.tr("settings.hex"))
			return
		}
		entry.SetText(string(b))
	}
	return mode, entry
}

func byteInputValue(mode *widget.Select, entry *widget.Entry, hexLabel string) ([]byte, error) {
	if mode.Selected == hexLabel {
		return protocol.ParseHex(entry.Text)
	}
	return []byte(entry.Text), nil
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
