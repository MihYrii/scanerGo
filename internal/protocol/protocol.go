package protocol

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// Terminator is the configured end-of-scan sequence.
type Terminator string

const (
	TermNone Terminator = "none"
	TermCR   Terminator = "cr"
	TermLF   Terminator = "lf"
	TermCRLF Terminator = "crlf"
)

var ErrInvalidTerminator = errors.New("protocol: invalid terminator")

func ParseTerminator(s string) (Terminator, error) {
	switch t := Terminator(strings.ToLower(strings.TrimSpace(s))); t {
	case "", TermNone:
		return TermNone, nil
	case TermCR, TermLF, TermCRLF:
		return t, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidTerminator, s)
	}
}

func (t Terminator) Bytes() []byte {
	switch t {
	case TermCR:
		return []byte{'\r'}
	case TermLF:
		return []byte{'\n'}
	case TermCRLF:
		return []byte{'\r', '\n'}
	default:
		return nil
	}
}

// Kind is a simplified barcode classification. It is not a full type system:
// the emulator just needs to know whether to prepend the AIM identifier.
type Kind int

const (
	KindEAN Kind = iota
	KindDataMatrix
	KindGS1DataMatrix
)

var aimGS1DataMatrix = []byte("]d2")

// Classify guesses the code kind from its bytes.
func Classify(payload []byte) Kind {
	if bytes.HasPrefix(payload, aimGS1DataMatrix) {
		return KindGS1DataMatrix
	}
	if (len(payload) == 8 || len(payload) == 13) && allDigits(payload) {
		return KindEAN
	}
	if bytes.Contains(payload, []byte{0x1d}) {
		return KindGS1DataMatrix
	}
	return KindDataMatrix
}

func allDigits(b []byte) bool {
	for _, c := range b {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Options controls wire framing. Prefix/Suffix are intentionally omitted in
// the simplified version; the user pastes ready-to-scan payloads.
type Options struct {
	Terminator Terminator
	AIM        bool
}

// Build returns AIM (if enabled for GS1 DataMatrix and not already present) +
// Payload + Terminator. It never mutates payload.
func Build(payload []byte, kind Kind, opts Options) []byte {
	term := opts.Terminator.Bytes()
	capacity := len(payload) + len(term) + len(aimGS1DataMatrix)
	out := make([]byte, 0, capacity)

	if opts.AIM && kind == KindGS1DataMatrix && !bytes.HasPrefix(payload, aimGS1DataMatrix) {
		out = append(out, aimGS1DataMatrix...)
	}
	out = append(out, payload...)
	out = append(out, term...)
	return out
}

// ConvertGS replaces textual GS representations with the real byte 0x1D.
// This is an explicit user action, never applied automatically.
func ConvertGS(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("[GS]"), []byte{0x1d})
	b = bytes.ReplaceAll(b, []byte("<GS>"), []byte{0x1d})
	b = bytes.ReplaceAll(b, []byte(`\x1D`), []byte{0x1d})
	b = bytes.ReplaceAll(b, []byte(`\x1d`), []byte{0x1d})
	return b
}

// WriteAll writes p completely, handling short writes. A return of (len(p), nil)
// is the only success condition.
func WriteAll(w io.Writer, p []byte) (int, error) {
	written := 0
	for written < len(p) {
		n, err := w.Write(p[written:])
		if n < 0 {
			return written, fmt.Errorf("protocol: writer returned negative count %d", n)
		}
		if n > len(p)-written {
			return written, fmt.Errorf("protocol: writer returned %d for %d-byte buffer", n, len(p)-written)
		}
		written += n
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrNoProgress
		}
	}
	return written, nil
}

// Hex formats bytes as uppercase hexadecimal pairs separated by one space.
func Hex(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(b)*3 - 1)
	const digits = "0123456789ABCDEF"
	for i, c := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteByte(digits[c>>4])
		sb.WriteByte(digits[c&0x0f])
	}
	return sb.String()
}

// HexCompact formats bytes as lowercase hexadecimal without separators.
func HexCompact(b []byte) string { return hex.EncodeToString(b) }

// ParseHex accepts hexadecimal pairs, with optional whitespace, ':', ',' and
// optional 0x prefixes.
func ParseHex(s string) ([]byte, error) {
	s = strings.ReplaceAll(s, "0x", "")
	s = strings.ReplaceAll(s, "0X", "")
	var clean strings.Builder
	clean.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) || r == ':' || r == ',' || r == '-' {
			continue
		}
		if !isHexRune(r) {
			return nil, fmt.Errorf("protocol: invalid hex character %q", r)
		}
		clean.WriteRune(r)
	}
	if clean.Len()%2 != 0 {
		return nil, fmt.Errorf("protocol: odd number of hex digits (%d)", clean.Len())
	}
	out, err := hex.DecodeString(clean.String())
	if err != nil {
		return nil, fmt.Errorf("protocol: decode hex: %w", err)
	}
	return out, nil
}

func isHexRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

// ASCII renders bytes for display: GS is shown as <GS>, CR/LF/TAB as escapes,
// other non-printable bytes as \xNN.
func ASCII(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	const digits = "0123456789ABCDEF"
	for _, c := range b {
		switch c {
		case 0x1d:
			sb.WriteString("<GS>")
		case '\r':
			sb.WriteString(`\r`)
		case '\n':
			sb.WriteString(`\n`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if c >= 0x20 && c <= 0x7e {
				sb.WriteByte(c)
			} else {
				sb.WriteString(`\x`)
				sb.WriteByte(digits[c>>4])
				sb.WriteByte(digits[c&0x0f])
			}
		}
	}
	return sb.String()
}
