package importer

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"eanscanner/internal/barcode"
)

func TestImportTXT(t *testing.T) {
	in := "\xef\xbb\xbf" + " 5901234123457 \r\n" + "010460000000000121ABC\x1d91XYZ\r\n"
	res := ImportTXT(strings.NewReader(in), barcode.TypeEAN13, Options{})
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", res.Errors)
	}
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(res.Records))
	}
	if string(res.Records[0].Payload) != " 5901234123457 " {
		t.Fatalf("payload was trimmed unexpectedly: %q", res.Records[0].Payload)
	}
	if !bytes.Contains(res.Records[1].Payload, []byte{0x1d}) {
		t.Fatal("internal GS was not preserved")
	}
}

func TestImportTXTTrimAndSkipEmpty(t *testing.T) {
	in := " a \n\n b \n"
	res := ImportTXT(strings.NewReader(in), barcode.TypeDataMatrix, Options{TrimSpace: true, SkipEmpty: true})
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2", len(res.Records))
	}
	for _, rec := range res.Records {
		if string(rec.Payload) != "a" && string(rec.Payload) != "b" {
			t.Fatalf("unexpected payload %q", rec.Payload)
		}
	}
}

func TestImportTXTGSEscapesOnlyWhenEnabled(t *testing.T) {
	in := `A\x1DB<GS>C` + "\n"
	without := ImportTXT(strings.NewReader(in), barcode.TypeGS1DataMatrix, Options{})
	if bytes.Contains(without.Records[0].Payload, []byte{0x1d}) {
		t.Fatal("GS conversion happened without the explicit option")
	}
	with := ImportTXT(strings.NewReader(in), barcode.TypeGS1DataMatrix, Options{DecodeGSEscapes: true})
	want := []byte("A\x1dB\x1dC")
	if !bytes.Equal(with.Records[0].Payload, want) {
		t.Fatalf("decoded = % X, want % X", with.Records[0].Payload, want)
	}
}

func TestImportTXTDuplicates(t *testing.T) {
	in := "abc\nabc\nxyz\n"
	res := ImportTXT(strings.NewReader(in), barcode.TypeDataMatrix, Options{})
	if len(res.Records) != 2 || len(res.Duplicates) != 1 || res.Skipped != 1 {
		t.Fatalf("unexpected duplicate result: %+v", res)
	}
}

func TestImportTXTExisting(t *testing.T) {
	existing := map[string]struct{}{barcode.Key(barcode.TypeDataMatrix, []byte("abc")): {}}
	res := ImportTXT(strings.NewReader("abc\n"), barcode.TypeDataMatrix, Options{Existing: existing})
	if len(res.Records) != 0 || len(res.Duplicates) != 1 {
		t.Fatalf("existing duplicate not detected: %+v", res)
	}
}

func TestImportCSV(t *testing.T) {
	in := "\xef\xbb\xbf" + "name,payload,extra\n" +
		"first,abc,1\n" +
		"second,\"01,23\",2\n" +
		",,3\n"
	res := ImportCSV(strings.NewReader(in), CSVOptions{
		PayloadColumn: "payload",
		NameColumn:    "name",
		Type:          barcode.TypeDataMatrix,
	})
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2; errors=%+v", len(res.Records), res.Errors)
	}
	if res.Records[0].Name != "first" || string(res.Records[0].Payload) != "abc" {
		t.Fatalf("unexpected first record: %+v", res.Records[0])
	}
	if string(res.Records[1].Payload) != "01,23" {
		t.Fatalf("quoted payload not preserved: %q", res.Records[1].Payload)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("empty payload row should be reported: %+v", res.Errors)
	}
}

func TestImportCSVNumericColumnsWithoutHeader(t *testing.T) {
	in := "abc,one\ndef,two\n"
	res := ImportCSV(strings.NewReader(in), CSVOptions{PayloadColumn: "1", NameColumn: "2", Type: barcode.TypeDataMatrix})
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2; errors=%+v", len(res.Records), res.Errors)
	}
	if res.Records[0].Name != "one" || string(res.Records[0].Payload) != "abc" {
		t.Fatalf("unexpected record: %+v", res.Records[0])
	}
}

func TestImportCSVBadRowDoesNotAbort(t *testing.T) {
	in := "payload,extra\nabc,1\n,2\ndef,3\n"
	res := ImportCSV(strings.NewReader(in), CSVOptions{PayloadColumn: "payload", Type: barcode.TypeDataMatrix})
	if len(res.Records) != 2 {
		t.Fatalf("records = %d, want 2; errors=%+v", len(res.Records), res.Errors)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %+v, want 1", res.Errors)
	}
}

func TestImportCSVDuplicates(t *testing.T) {
	in := "payload\nabc\nabc\n"
	res := ImportCSV(strings.NewReader(in), CSVOptions{PayloadColumn: "payload", Type: barcode.TypeDataMatrix})
	if len(res.Records) != 1 || len(res.Duplicates) != 1 {
		t.Fatalf("duplicates not detected: %+v", res)
	}
}

func TestImportCSVMissingColumn(t *testing.T) {
	res := ImportCSV(strings.NewReader("a,b\n1,2\n"), CSVOptions{PayloadColumn: "payload", Type: barcode.TypeDataMatrix})
	if len(res.Errors) == 0 {
		t.Fatal("missing column not reported")
	}
	if !strings.Contains(res.Errors[0].Err.Error(), "not found") {
		t.Fatalf("unexpected error: %v", res.Errors[0].Err)
	}
}

func TestImportInvalidType(t *testing.T) {
	res := ImportTXT(strings.NewReader("x\n"), barcode.Type("bad"), Options{})
	if len(res.Errors) == 0 || !errors.Is(res.Errors[0].Err, barcode.ErrInvalidType) {
		t.Fatalf("invalid type not reported: %+v", res.Errors)
	}
}
