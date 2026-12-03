package protocol

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"eanscanner/internal/barcode"
)

func TestBuildOrderPrefixAIMPayload(t *testing.T) {
	payload := []byte("010460000000000121ABC")
	opts := Options{
		Prefix:     []byte{0x02},
		Suffix:     []byte{0x03},
		Terminator: TermCRLF,
		AIM:        true,
	}
	got := Build(payload, barcode.TypeGS1DataMatrix, opts)
	want := append([]byte{0x02}, []byte("]d2")...)
	want = append(want, payload...)
	want = append(want, 0x03, '\r', '\n')
	if !bytes.Equal(got, want) {
		t.Fatalf("Build() = % X, want % X", got, want)
	}
	if !bytes.Equal(payload, []byte("010460000000000121ABC")) {
		t.Fatal("Build mutated the payload")
	}
}

func TestBuildAIMRules(t *testing.T) {
	opts := Options{AIM: true}
	if got := Build([]byte("abc"), barcode.TypeDataMatrix, opts); bytes.Contains(got, []byte("]d2")) {
		t.Fatal("AIM added to plain Data Matrix")
	}
	if got := Build([]byte("abc"), barcode.TypeGS1DataMatrix, Options{}); bytes.Contains(got, []byte("]d2")) {
		t.Fatal("AIM added while disabled")
	}
	if got := Build([]byte("]d2abc"), barcode.TypeGS1DataMatrix, opts); bytes.Count(got, []byte("]d2")) != 1 {
		t.Fatalf("payload AIM duplicated: %q", got)
	}
	if got := Build([]byte("abc"), barcode.TypeGS1DataMatrix, Options{Prefix: []byte("x]d2"), AIM: true}); bytes.Count(got, []byte("]d2")) != 1 {
		t.Fatalf("prefix AIM duplicated: %q", got)
	}
}

func TestTerminators(t *testing.T) {
	cases := map[Terminator][]byte{
		TermNone: nil,
		TermCR:   {0x0d},
		TermLF:   {0x0a},
		TermCRLF: {0x0d, 0x0a},
	}
	for term, want := range cases {
		if got := Build([]byte("x"), barcode.TypeEAN13, Options{Terminator: term}); !bytes.HasSuffix(got, want) || len(got) != 1+len(want) {
			t.Errorf("%s: got % X, want suffix % X", term, got, want)
		}
	}
	if _, err := ParseTerminator("crlf"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseTerminator("nope"); !errors.Is(err, ErrInvalidTerminator) {
		t.Fatalf("expected ErrInvalidTerminator, got %v", err)
	}
}

func TestHexRoundTrip(t *testing.T) {
	in := []byte{0x00, 0x1d, 0x0a, 0xff}
	got, err := ParseHex(Hex(in))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, in) {
		t.Fatalf("round trip = % X, want % X", got, in)
	}
	for _, s := range []string{"0x00 1D 0A FF", "00:1d:0a:ff", "001D0AFF"} {
		got, err := ParseHex(s)
		if err != nil || !bytes.Equal(got, in) {
			t.Errorf("ParseHex(%q) = % X, %v", s, got, err)
		}
	}
	if _, err := ParseHex("ABC"); err == nil {
		t.Fatal("odd hex accepted")
	}
	if _, err := ParseHex("zz"); err == nil {
		t.Fatal("invalid hex accepted")
	}
}

func TestASCII(t *testing.T) {
	got := ASCII([]byte{'A', 0x1d, 'B', '\r', '\n', 0x00})
	want := "A<GS>B\\r\\n\\x00"
	if got != want {
		t.Fatalf("ASCII() = %q, want %q", got, want)
	}
}

type shortWriter struct {
	max   int
	buf   bytes.Buffer
	calls int
}

func (w *shortWriter) Write(p []byte) (int, error) {
	w.calls++
	n := len(p)
	if n > w.max {
		n = w.max
	}
	return w.buf.Write(p[:n])
}

func TestWriteAllShortWrites(t *testing.T) {
	w := &shortWriter{max: 2}
	in := []byte("abcdefgh")
	n, err := WriteAll(w, in)
	if err != nil || n != len(in) || !bytes.Equal(w.buf.Bytes(), in) {
		t.Fatalf("WriteAll = %d, %v, %q", n, err, w.buf.Bytes())
	}
	if w.calls < 2 {
		t.Fatal("writer was not called repeatedly")
	}
}

type errWriter struct{ n int }

func (w *errWriter) Write(p []byte) (int, error) {
	if w.n > len(p) {
		w.n = len(p)
	}
	n := w.n
	w.n = 0
	return n, io.ErrClosedPipe
}

func TestWriteAllReportsPartialError(t *testing.T) {
	n, err := WriteAll(&errWriter{n: 3}, []byte("abcdef"))
	if n != 3 || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("WriteAll = %d, %v", n, err)
	}
}
