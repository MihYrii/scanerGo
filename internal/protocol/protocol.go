package protocol

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"eanscanner/internal/barcode"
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

// Options controls the wire framing. AIM applies only to GS1 DataMatrix.
type Options struct {
	Prefix     []byte
	Suffix     []byte
	Terminator Terminator
	AIM        bool
}

var aimGS1DataMatrix = []byte("]d2")

// Build returns Prefix + AIM (if enabled and not already present) + Payload +
// Suffix + Terminator. It never mutates Payload or the option slices.
func Build(payload []byte, typ barcode.Type, opts Options) []byte {
	term := opts.Terminator.Bytes()
	capacity := len(opts.Prefix) + len(payload) + len(opts.Suffix) + len(term) + len(aimGS1DataMatrix)
	out := make([]byte, 0, capacity)
	out = append(out, opts.Prefix...)

	if opts.AIM && typ == barcode.TypeGS1DataMatrix &&
		!bytes.HasSuffix(opts.Prefix, aimGS1DataMatrix) &&
		!bytes.HasPrefix(payload, aimGS1DataMatrix) {
		out = append(out, aimGS1DataMatrix...)
	}

	out = append(out, payload...)
	out = append(out, opts.Suffix...)
	out = append(out, term...)
	return out
}

// WriteAll writes p completely, handling short writes. It returns the number of
// bytes written and the first error. A return of (len(p), nil) is the only
// success condition.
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

// ParseHex accepts hexadecimal pairs, with optional whitespace, ':' and ','
// separators and optional 0x prefixes.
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

// ASCII renders bytes for the GUI/log: GS is shown as <GS>, CR/LF/TAB as
// escapes, other non-printable bytes as \xNN. It is display-only.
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
