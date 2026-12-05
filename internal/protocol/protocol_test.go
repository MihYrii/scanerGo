package protocol

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		payload []byte
		want    Kind
	}{
		{[]byte("5901234123457"), KindEAN},
		{[]byte("96385074"), KindEAN},
		{[]byte("010460000000000121ABC\x1d91XYZ"), KindGS1DataMatrix},
		{[]byte("]d2010460000000000121ABC"), KindGS1DataMatrix},
		{[]byte("SOME-DATA-MATRIX"), KindDataMatrix},
	}
	for _, tc := range cases {
		if got := Classify(tc.payload); got != tc.want {
			t.Errorf("Classify(%q) = %v, want %v", tc.payload, got, tc.want)
		}
	}
}

func TestBuildAIM(t *testing.T) {
	payload := []byte("010460000000000121ABC\x1d91XYZ")
	got := Build(payload, KindGS1DataMatrix, Options{AIM: true})
	if !bytes.HasPrefix(got, []byte("]d2")) {
		t.Fatalf("AIM not prepended: % X", got)
	}
	if !bytes.Equal(got[3:], payload) {
		t.Fatalf("payload changed: % X", got[3:])
	}

	// no duplicate
	dup := Build([]byte("]d2abc"), KindGS1DataMatrix, Options{AIM: true})
	if bytes.Count(dup, []byte("]d2")) != 1 {
		t.Fatalf("duplicate AIM: % X", dup)
	}
	// plain DataMatrix never gets AIM
	dm := Build([]byte("abc"), KindDataMatrix, Options{AIM: true})
	if bytes.Contains(dm, []byte("]d2")) {
		t.Fatalf("AIM added to plain DM: % X", dm)
	}
	// disabled
	off := Build(payload, KindGS1DataMatrix, Options{AIM: false})
	if bytes.Contains(off, []byte("]d2")) {
		t.Fatalf("AIM added while disabled: % X", off)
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
		got := Build([]byte("x"), KindEAN, Options{Terminator: term})
		if !bytes.HasSuffix(got, want) || len(got) != 1+len(want) {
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

func TestConvertGS(t *testing.T) {
	got := ConvertGS([]byte("01[GS]21abc<GS>91xyz\\x1D92q"))
	want := []byte("01\x1d21abc\x1d91xyz\x1d92q")
	if !bytes.Equal(got, want) {
		t.Fatalf("ConvertGS = % X, want % X", got, want)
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
