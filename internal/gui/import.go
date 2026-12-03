package gui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"eanscanner/internal/barcode"
	"eanscanner/internal/importer"
)

func (g *GUI) showImportDialog(csvFormat bool) {
	typeSel := widget.NewSelect([]string{
		string(barcode.TypeEAN8), string(barcode.TypeEAN13),
		string(barcode.TypeDataMatrix), string(barcode.TypeGS1DataMatrix),
	}, nil)
	typeSel.SetSelected(string(barcode.TypeDataMatrix))
	trim := widget.NewCheck(g.tr("import.trim"), nil)
	decode := widget.NewCheck(g.tr("import.decode_gs"), nil)
	payloadCol := widget.NewEntry()
	payloadCol.SetText("payload")
	nameCol := widget.NewEntry()
	nameCol.SetText("name")

	csvBox := container.NewVBox(
		widget.NewLabel(g.tr("import.payload_col")),
		payloadCol,
		widget.NewLabel(g.tr("import.name_col")),
		nameCol,
	)
	var d *dialog.CustomDialog

	choose := widget.NewButton(g.tr("import.select_file"), func() {
		d.Hide()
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
			typ, err := barcode.ParseType(typeSel.Selected)
			if err != nil {
				g.showError(err)
				return
			}
			opts := importer.Options{
				TrimSpace:       trim.Checked,
				SkipEmpty:       true,
				DecodeGSEscapes: decode.Checked,
			}
			var res importer.Result
			if csvFormat {
				res, err = g.svc.ImportCSVFile(path, importer.CSVOptions{
					PayloadColumn: payloadCol.Text,
					NameColumn:    nameCol.Text,
					Type:          typ,
					Options:       opts,
				})
			} else {
				res, err = g.svc.ImportTXTFile(path, typ, opts)
			}
			if err != nil {
				g.showError(err)
				return
			}
			added, addErr := g.svc.AddImported(res.Records)
			if addErr != nil {
				g.showError(addErr)
				return
			}
			msg := fmt.Sprintf("%s: %d\n%s: %d\n%s: %d",
				g.tr("import.added"), added,
				g.tr("import.skipped"), len(res.Duplicates),
				g.tr("import.errors"), len(res.Errors))
			for i, rowErr := range res.Errors {
				if i >= 5 {
					msg += "\n…"
					break
				}
				msg += fmt.Sprintf("\n%d: %v", rowErr.Line, rowErr.Err)
			}
			g.info(msg)
			g.refreshBarcodes()
		}, g.win)
	})

	title := g.tr("import.txt")
	if csvFormat {
		title = g.tr("import.csv")
	}
	content := container.NewVBox(
		widget.NewLabel(title),
		widget.NewLabel(g.tr("import.type")),
		typeSel,
		trim, decode,
	)
	if csvFormat {
		content.Add(csvBox)
	}
	content.Add(choose)
	content.Add(widget.NewButton(g.tr("common.close"), func() { d.Hide() }))
	d = dialog.NewCustom(title, g.tr("common.close"), content, g.win)
	d.Show()
	d.Resize(fyne.NewSize(560, 460))
}
