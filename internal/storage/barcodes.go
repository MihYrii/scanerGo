package storage

import (
	"encoding/json"
	"fmt"
	"os"

	"eanscanner/internal/barcode"
)

// ExportBarcodes writes the barcode list as JSON + Base64 to an arbitrary path.
func ExportBarcodes(path string, items []barcode.Barcode) error {
	if items == nil {
		items = []barcode.Barcode{}
	}
	raw, err := json.MarshalIndent(barcodesFile{Version: 1, Barcodes: items}, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal export: %w", err)
	}
	return AtomicWriteFile(path, append(raw, '\n'), 0o600)
}

// ImportBarcodes reads a JSON + Base64 barcode file and validates its shape.
func ImportBarcodes(path string) ([]barcode.Barcode, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("storage: read import: %w", err)
	}
	var file barcodesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("storage: parse import: %w", err)
	}
	seen := make(map[string]struct{}, len(file.Barcodes))
	for i, b := range file.Barcodes {
		if !b.Type.Valid() {
			return nil, fmt.Errorf("storage: import barcode #%d has invalid type %q", i, b.Type)
		}
		if b.ID == "" {
			file.Barcodes[i].ID = barcode.NewID()
		}
		if _, ok := seen[file.Barcodes[i].ID]; ok {
			return nil, fmt.Errorf("storage: import contains duplicate id %s", file.Barcodes[i].ID)
		}
		seen[file.Barcodes[i].ID] = struct{}{}
	}
	return file.Barcodes, nil
}
