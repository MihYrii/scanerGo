package importer

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"eanscanner/internal/barcode"
)

// Options controls payload-preserving import behavior.
type Options struct {
	TrimSpace       bool
	SkipEmpty       bool
	DecodeGSEscapes bool
	Existing        map[string]struct{}
}

type Record struct {
	Name    string
	Type    barcode.Type
	Payload []byte
	Line    int
}

type RowError struct {
	Line int
	Err  error
}

type Result struct {
	Records    []Record
	Errors     []RowError
	Duplicates []int
	Skipped    int
}

func (r *Result) addError(line int, err error) {
	r.Errors = append(r.Errors, RowError{Line: line, Err: err})
}

func (r *Result) accept(rec Record, opts *Options, seen map[string]struct{}) {
	key := barcode.Key(rec.Type, rec.Payload)
	if _, ok := seen[key]; ok {
		r.Duplicates = append(r.Duplicates, rec.Line)
		r.Skipped++
		return
	}
	if opts.Existing != nil {
		if _, ok := opts.Existing[key]; ok {
			r.Duplicates = append(r.Duplicates, rec.Line)
			r.Skipped++
			return
		}
	}
	seen[key] = struct{}{}
	r.Records = append(r.Records, rec)
}

func decodePayload(payload []byte, opts Options) []byte {
	if opts.DecodeGSEscapes {
		payload = bytes.ReplaceAll(payload, []byte(`\x1D`), []byte{0x1d})
		payload = bytes.ReplaceAll(payload, []byte(`<GS>`), []byte{0x1d})
	}
	return payload
}

func normalizeLine(line []byte, opts Options) []byte {
	if opts.TrimSpace {
		line = bytes.TrimSpace(line)
	}
	return line
}

// ImportTXT reads one record per line. UTF-8 BOM is removed only at the start.
// Internal spaces and control bytes are preserved unless TrimSpace is enabled.
func ImportTXT(r io.Reader, typ barcode.Type, opts Options) Result {
	var res Result
	if !typ.Valid() {
		res.addError(0, fmt.Errorf("%w: %s", barcode.ErrInvalidType, typ))
		return res
	}
	br := bufio.NewReaderSize(r, 64*1024)
	seen := make(map[string]struct{})
	lineNo := 0
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) > 0 {
			lineNo++
			if lineNo == 1 {
				raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
			}
			// Remove only the line terminator, never internal bytes.
			if len(raw) > 0 && raw[len(raw)-1] == '\n' {
				raw = raw[:len(raw)-1]
			}
			if len(raw) > 0 && raw[len(raw)-1] == '\r' {
				raw = raw[:len(raw)-1]
			}
			payload := normalizeLine(raw, opts)
			if opts.SkipEmpty && len(payload) == 0 {
				continue
			}
			payload = decodePayload(payload, opts)
			res.accept(Record{
				Name:    string(payload),
				Type:    typ,
				Payload: append([]byte(nil), payload...),
				Line:    lineNo,
			}, &opts, seen)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				res.addError(lineNo, err)
			}
			break
		}
	}
	return res
}

// CSVOptions selects columns by header name (case-insensitive) or by a
// 1-based numeric index.
type CSVOptions struct {
	PayloadColumn string
	NameColumn    string
	Type          barcode.Type
	Options
}

// ImportCSV streams a CSV file, reports errors per row and never aborts the
// whole import for a single bad record. A BOM is stripped. The first row is
// treated as a header when a named column matches; with numeric columns it is
// treated as data unless it contains a matching header name.
func ImportCSV(r io.Reader, opts CSVOptions) Result {
	var res Result
	if !opts.Type.Valid() {
		res.addError(0, fmt.Errorf("%w: %s", barcode.ErrInvalidType, opts.Type))
		return res
	}
	br := bufio.NewReaderSize(r, 64*1024)
	if b, err := br.Peek(3); err == nil && bytes.Equal(b, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = false
	first, err := cr.Read()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			res.addError(1, err)
		}
		return res
	}

	header := false
	payloadIdx, nameIdx := -1, -1
	if opts.PayloadColumn == "" {
		res.addError(1, errors.New("payload column is not selected"))
		return res
	}
	if idx, err := strconv.Atoi(strings.TrimSpace(opts.PayloadColumn)); err == nil {
		payloadIdx = idx - 1
	} else {
		payloadIdx = findColumn(first, opts.PayloadColumn)
		if payloadIdx >= 0 {
			header = true
		}
	}
	if opts.NameColumn != "" {
		if idx, err := strconv.Atoi(strings.TrimSpace(opts.NameColumn)); err == nil {
			nameIdx = idx - 1
		} else {
			nameIdx = findColumn(first, opts.NameColumn)
			if nameIdx >= 0 {
				header = true
			}
		}
	}
	if payloadIdx < 0 {
		res.addError(1, fmt.Errorf("payload column %q not found", opts.PayloadColumn))
		return res
	}
	if opts.NameColumn != "" && nameIdx < 0 {
		res.addError(1, fmt.Errorf("name column %q not found", opts.NameColumn))
		return res
	}
	seen := make(map[string]struct{})
	line := 1
	if !header {
		// Numeric columns: the first row is data.
		res.processCSVRecord(first, 1, payloadIdx, nameIdx, opts, &res, seen)
	}
	for {
		rec, err := cr.Read()
		line++
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			res.addError(line, err)
			break
		}
		res.processCSVRecord(rec, line, payloadIdx, nameIdx, opts, &res, seen)
	}
	return res
}

func (r *Result) processCSVRecord(rec []string, line, payloadIdx, nameIdx int, opts CSVOptions, res *Result, seen map[string]struct{}) {
	if payloadIdx < 0 || payloadIdx >= len(rec) {
		res.addError(line, fmt.Errorf("payload column %d is missing", payloadIdx+1))
		return
	}
	payload := []byte(rec[payloadIdx])
	if opts.TrimSpace {
		payload = bytes.TrimSpace(payload)
	}
	if opts.SkipEmpty && len(payload) == 0 {
		return
	}
	if len(payload) == 0 {
		res.addError(line, errors.New("empty payload"))
		return
	}
	payload = decodePayload(payload, opts.Options)
	name := string(payload)
	if nameIdx >= 0 {
		if nameIdx >= len(rec) {
			res.addError(line, fmt.Errorf("name column %d is missing", nameIdx+1))
			return
		}
		name = rec[nameIdx]
	}
	res.accept(Record{
		Name:    name,
		Type:    opts.Type,
		Payload: append([]byte(nil), payload...),
		Line:    line,
	}, &opts.Options, seen)
}

func findColumn(header []string, name string) int {
	for i, h := range header {
		if strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(name)) {
			return i
		}
	}
	return -1
}
