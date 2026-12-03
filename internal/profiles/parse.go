package profiles

import (
	"bytes"
	"fmt"
	"strings"

	"eanscanner/internal/barcode"
)

type Severity int

const (
	SeverityWarning Severity = iota
	SeverityError
)

type Issue struct {
	Severity Severity
	AI       string
	Offset   int
	Message  string
}

func (i Issue) Error() string {
	if i.AI != "" {
		return fmt.Sprintf("AI %s: %s", i.AI, i.Message)
	}
	return i.Message
}

type Field struct {
	AI    string
	Value []byte
}

func (f Field) Bytes() []byte {
	out := make([]byte, 0, len(f.AI)+len(f.Value))
	out = append(out, f.AI...)
	out = append(out, f.Value...)
	return out
}

type Mode string

const (
	ModeStrict Mode = "strict"
	ModeFree   Mode = "free"
)

var aimGS1 = []byte("]d2")

// Parse splits a GS1 payload into AI fields. It never modifies payload. A
// leading ]d2 is treated as an AIM marker for parsing only. Parsing errors are
// returned as Issues and do not stop the rest of the scan.
func Parse(payload []byte, prof *Profile) ([]Field, []Issue) {
	var fields []Field
	var issues []Issue
	if bytes.HasPrefix(payload, aimGS1) {
		payload = payload[len(aimGS1):]
	}
	offset := 0
	for offset < len(payload) {
		if payload[offset] == 0x1d {
			issues = append(issues, Issue{Severity: SeverityError, Offset: offset, Message: "unexpected group separator"})
			offset++
			continue
		}

		code, ai, ok := matchAI(payload[offset:], prof)
		if !ok {
			issues = append(issues, Issue{Severity: SeverityError, Offset: offset, Message: "unknown application identifier"})
			break
		}
		offset += len(code)
		start := offset

		if ai.FixedLength > 0 {
			if offset+ai.FixedLength > len(payload) {
				issues = append(issues, Issue{Severity: SeverityError, AI: code, Offset: start, Message: "value shorter than fixed length"})
				fields = append(fields, Field{AI: code, Value: append([]byte(nil), payload[start:]...)})
				break
			}
			value := payload[start : start+ai.FixedLength]
			offset += ai.FixedLength
			fields = append(fields, Field{AI: code, Value: append([]byte(nil), value...)})
			checkFieldCharset(code, value, ai, start, &issues)
			continue
		}

		end := start
		for end < len(payload) && payload[end] != 0x1d {
			end++
		}
		value := payload[start:end]
		if len(value) < ai.MinLength {
			issues = append(issues, Issue{Severity: SeverityError, AI: code, Offset: start, Message: "value shorter than minimum"})
		}
		if ai.MaxLength > 0 && len(value) > ai.MaxLength {
			issues = append(issues, Issue{Severity: SeverityError, AI: code, Offset: start, Message: "value longer than maximum"})
		}
		checkFieldCharset(code, value, ai, start, &issues)
		fields = append(fields, Field{AI: code, Value: append([]byte(nil), value...)})
		offset = end
		if offset < len(payload) && payload[offset] == 0x1d {
			offset++
			if offset == len(payload) {
				issues = append(issues, Issue{Severity: SeverityWarning, Offset: offset - 1, Message: "trailing group separator"})
			}
		}
	}
	return fields, issues
}

func matchAI(data []byte, prof *Profile) (string, AI, bool) {
	for l := 4; l >= 2; l-- {
		if len(data) < l {
			continue
		}
		code := string(data[:l])
		if !validAICode(code) {
			continue
		}
		if ai, ok := lookupAI(prof, code); ok {
			return code, ai, true
		}
	}
	return "", AI{}, false
}

func checkFieldCharset(code string, value []byte, ai AI, offset int, issues *[]Issue) {
	if !validCharset(value, ai.Charset) {
		*issues = append(*issues, Issue{Severity: SeverityError, AI: code, Offset: offset, Message: "value contains characters outside " + ai.Charset})
	}
}

// Validate parses and applies profile ordering/required-AI checks. In Free
// mode the caller shows these issues as warnings and must not block sending;
// Validate itself always reports the same severities.
func Validate(payload []byte, typ barcode.Type, prof *Profile, mode Mode) []Issue {
	if typ != barcode.TypeGS1DataMatrix {
		return nil
	}
	fields, issues := Parse(payload, prof)
	if prof == nil {
		return issues
	}
	present := make(map[string]bool, len(fields))
	for _, f := range fields {
		present[f.AI] = true
	}
	for _, ai := range prof.AIs {
		if ai.Required && !present[ai.AI] {
			issues = append(issues, Issue{Severity: SeverityError, AI: ai.AI, Message: "required AI is missing"})
		}
	}
	order := prof.AICodeSet()
	last := -1
	for _, f := range fields {
		idx, ok := order[f.AI]
		if !ok {
			continue
		}
		if idx < last {
			issues = append(issues, Issue{Severity: SeverityError, AI: f.AI, Message: "AI is out of the profile order"})
		}
		last = idx
	}
	_ = mode
	return issues
}

// BuildFields assembles fields into a payload. GS is inserted after every
// variable-length field except the last one. Field values are never modified.
func BuildFields(fields []Field, prof *Profile) ([]byte, error) {
	var out []byte
	for i, f := range fields {
		if !validAICode(f.AI) {
			return nil, fmt.Errorf("profiles: invalid AI %q", f.AI)
		}
		ai, ok := lookupAI(prof, f.AI)
		if !ok {
			return nil, fmt.Errorf("profiles: unknown AI %q", f.AI)
		}
		if ai.FixedLength > 0 && len(f.Value) != ai.FixedLength {
			return nil, fmt.Errorf("profiles: AI %s needs %d bytes, got %d", f.AI, ai.FixedLength, len(f.Value))
		}
		if ai.FixedLength == 0 {
			if len(f.Value) < ai.MinLength {
				return nil, fmt.Errorf("profiles: AI %s value shorter than %d", f.AI, ai.MinLength)
			}
			if ai.MaxLength > 0 && len(f.Value) > ai.MaxLength {
				return nil, fmt.Errorf("profiles: AI %s value longer than %d", f.AI, ai.MaxLength)
			}
		}
		if !validCharset(f.Value, ai.Charset) {
			return nil, fmt.Errorf("profiles: AI %s value violates charset %s", f.AI, ai.Charset)
		}
		out = append(out, f.AI...)
		out = append(out, f.Value...)
		if ai.IsVariable() && i != len(fields)-1 {
			out = append(out, 0x1d)
		}
	}
	return out, nil
}

// DisplayAI is a small helper for the GUI: "AI: value" with GS rendered.
func DisplayAI(f Field) string {
	return f.AI + ": " + strings.ReplaceAll(string(f.Value), "\x1d", "<GS>")
}
