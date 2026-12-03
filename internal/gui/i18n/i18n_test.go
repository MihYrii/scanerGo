package i18n

import "testing"

func TestCatalogsComplete(t *testing.T) {
	for _, lang := range []Lang{RU, EN} {
		if missing := Missing(lang); len(missing) > 0 {
			t.Fatalf("%s catalog is missing keys: %v", lang, missing)
		}
	}
	for _, key := range Keys() {
		if got := T(RU, key); got == "" {
			t.Fatalf("empty RU translation for %q", key)
		}
		if got := T(EN, key); got == "" {
			t.Fatalf("empty EN translation for %q", key)
		}
	}
}

func TestParse(t *testing.T) {
	if Parse("EN") != EN || Parse("") != RU || Parse("de") != RU {
		t.Fatal("unexpected language parsing")
	}
	if T(RU, "missing.key") != "missing.key" {
		t.Fatal("missing key fallback failed")
	}
}
