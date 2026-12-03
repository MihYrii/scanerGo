package barcode

import (
	"bytes"
	"errors"
	"testing"
)

func TestEANCheckDigit(t *testing.T) {
	tests := []struct {
		body string
		want byte
	}{
		{"590123412345", '7'},
		{"9638507", '4'},
		{"400638133393", '1'},
	}
	for _, tc := range tests {
		got, err := EANCheckDigit([]byte(tc.body))
		if err != nil {
			t.Fatalf("EANCheckDigit(%q): %v", tc.body, err)
		}
		if got != tc.want {
			t.Errorf("EANCheckDigit(%q) = %c, want %c", tc.body, got, tc.want)
		}
	}
	if _, err := EANCheckDigit([]byte("12a")); err == nil {
		t.Error("expected error for non-digit body")
	}
}

func TestValidateEAN(t *testing.T) {
	valid13 := []byte("5901234123457")
	valid8 := []byte("96385074")
	if err := ValidateEAN(valid13, TypeEAN13, true); err != nil {
		t.Errorf("valid EAN-13 rejected: %v", err)
	}
	if err := ValidateEAN(valid8, TypeEAN8, true); err != nil {
		t.Errorf("valid EAN-8 rejected: %v", err)
	}
	if err := ValidateEAN([]byte("5901234123458"), TypeEAN13, true); err == nil {
		t.Error("bad check digit accepted")
	}
	if err := ValidateEAN([]byte("5901234123458"), TypeEAN13, false); err != nil {
		t.Errorf("check-digit-disabled validation rejected: %v", err)
	}
	if err := ValidateEAN(valid13, TypeEAN8, true); err == nil {
		t.Error("wrong length accepted")
	}
	if err := ValidateEAN([]byte("59012341234X7"), TypeEAN13, false); err == nil {
		t.Error("non-digit accepted")
	}
}

func TestManagerCRUDAndCopies(t *testing.T) {
	m := NewManager(nil)
	b, err := m.Add(New("test", TypeDataMatrix, []byte{0x00, 0x1d, 0xff}))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := m.Get(b.ID)
	if !ok {
		t.Fatal("added barcode not found")
	}
	got.Payload[0] = 0x42
	if again, _ := m.Get(b.ID); again.Payload[0] != 0x00 {
		t.Fatal("manager returned a shallow copy")
	}

	cp, err := m.Copy(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cp.ID == b.ID || !bytes.Equal(cp.Payload, b.Payload) {
		t.Fatal("copy is not an independent barcode with the same payload")
	}

	b.Name = "updated"
	if err := m.Update(b); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(b.ID); got.Name != "updated" {
		t.Fatal("update not applied")
	}
	if err := m.Delete(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Get(b.ID); ok {
		t.Fatal("delete not applied")
	}
	if err := m.Delete("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestManagerDuplicateKey(t *testing.T) {
	m := NewManager(nil)
	b, _ := m.Add(New("a", TypeEAN13, []byte("5901234123457")))
	got, ok := m.FindByKey(TypeEAN13, []byte("5901234123457"))
	if !ok || got.ID != b.ID {
		t.Fatal("FindByKey did not find the barcode")
	}
	if _, ok := m.FindByKey(TypeEAN8, []byte("5901234123457")); ok {
		t.Fatal("FindByKey matched a different type")
	}
}

func TestParseType(t *testing.T) {
	for _, s := range []string{"ean13", " EAN8 ", "datamatrix", "gs1_datamatrix"} {
		if _, err := ParseType(s); err != nil {
			t.Errorf("ParseType(%q): %v", s, err)
		}
	}
	if _, err := ParseType("code128"); !errors.Is(err, ErrInvalidType) {
		t.Fatalf("expected ErrInvalidType, got %v", err)
	}
}
