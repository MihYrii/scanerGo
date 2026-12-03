package profiles

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"eanscanner/internal/barcode"
)

func testProfile() *Profile {
	return &Profile{
		ID:      "test",
		Name:    "test",
		Kind:    KindGS1,
		Version: "1",
		Source:  "test",
		AIs: []AI{
			{AI: "01", FixedLength: 14, Required: true, Charset: "digits"},
			{AI: "21", Variable: true, MinLength: 1, MaxLength: 20, Required: true, Charset: "any"},
			{AI: "91", Variable: true, MinLength: 1, MaxLength: 90, Required: true, Charset: "any"},
			{AI: "92", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		},
	}
}

func TestParseAndBuildFields(t *testing.T) {
	p := testProfile()
	payload := []byte("010460000000000121ABC\x1d91XYZ")
	fields, issues := Parse(payload, p)
	for _, is := range issues {
		if is.Severity == SeverityError {
			t.Fatalf("parse error: %s", is)
		}
	}
	if len(fields) != 3 {
		t.Fatalf("fields = %d, want 3: %+v", len(fields), fields)
	}
	if fields[1].AI != "21" || string(fields[1].Value) != "ABC" {
		t.Fatalf("unexpected serial field: %+v", fields[1])
	}
	if fields[2].AI != "91" || string(fields[2].Value) != "XYZ" {
		t.Fatalf("unexpected AI 91 field: %+v", fields[2])
	}

	built, err := BuildFields(fields, p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(built, payload) {
		t.Fatalf("BuildFields = % X, want % X", built, payload)
	}
}

func TestParseMissingGSIsDetected(t *testing.T) {
	p := testProfile()
	payload := []byte("010460000000000121ABC91XYZ")
	// The parser cannot see a missing separator inside a variable-length value;
	// strict profile validation must report the missing required AI.
	issues := Validate(payload, barcode.TypeGS1DataMatrix, p, ModeStrict)
	found := false
	for _, is := range issues {
		if is.AI == "91" && is.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing AI 91 not reported: %+v", issues)
	}
}

func TestValidateRequiredAndOrder(t *testing.T) {
	p := testProfile()
	// AI 21 before AI 01 violates the profile order.
	payload := []byte("21ABC\x1d0104600000000001")
	issues := Validate(payload, barcode.TypeGS1DataMatrix, p, ModeStrict)
	var orderErr bool
	for _, is := range issues {
		if is.Message == "AI is out of the profile order" {
			orderErr = true
		}
	}
	if !orderErr {
		t.Fatalf("order violation not reported: %+v", issues)
	}
}

func TestParseUnexpectedGSAndUnknownAI(t *testing.T) {
	p := testProfile()
	_, issues := Parse([]byte("\x1d0104600000000001"), p)
	if len(issues) == 0 {
		t.Fatal("leading GS not reported")
	}
	_, issues = Parse([]byte("77abc"), p)
	if len(issues) == 0 {
		t.Fatal("unknown AI not reported")
	}
}

func TestParseAIMPassthrough(t *testing.T) {
	p := testProfile()
	payload := []byte("]d2" + "010460000000000121ABC")
	fields, issues := Parse(payload, p)
	for _, is := range issues {
		if is.Severity == SeverityError {
			t.Fatalf("AIM-prefixed payload rejected: %s", is)
		}
	}
	if len(fields) != 2 || fields[0].AI != "01" {
		t.Fatalf("unexpected fields: %+v", fields)
	}
}

func TestValidateProfileRejectsProductGroup(t *testing.T) {
	p := Profile{ID: "x", Name: "x", Kind: Kind("product_group"), Version: "1", Source: "s"}
	if err := ValidateProfile(p); !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("product_group accepted: %v", err)
	}
}

func TestManagerBuiltinsAndUserProfiles(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.List(KindGS1)) == 0 || len(m.List(KindScanner)) == 0 {
		t.Fatal("built-in profiles missing")
	}
	custom := testProfile()
	custom.ID = "custom"
	if err := m.Upsert(*custom); err != nil {
		t.Fatal(err)
	}
	if got, ok := m.Get("custom"); !ok || got.ID != "custom" {
		t.Fatal("upserted profile not found")
	}
	exported := filepath.Join(t.TempDir(), "custom.json")
	if err := m.Export("custom", exported); err != nil {
		t.Fatal(err)
	}
	m2, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Import(exported); err != nil {
		t.Fatal(err)
	}
	if _, ok := m2.Get("custom"); !ok {
		t.Fatal("imported profile not found")
	}
	if err := m2.Delete("custom"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m2.Get("custom"); ok {
		t.Fatal("deleted profile still present")
	}
	if err := m2.Delete("scanner-default"); !errors.Is(err, ErrBuiltin) {
		t.Fatalf("builtin deletion: %v", err)
	}
}

func TestManagerSkipsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Warnings()) == 0 {
		t.Fatal("broken profile file was not reported")
	}
}

func TestBuildFieldsValidates(t *testing.T) {
	p := testProfile()
	if _, err := BuildFields([]Field{{AI: "01", Value: []byte("short")}}, p); err == nil {
		t.Fatal("short fixed field accepted")
	}
	if _, err := BuildFields([]Field{{AI: "99", Value: []byte("x")}}, p); err == nil {
		t.Fatal("unknown AI accepted")
	}
}
