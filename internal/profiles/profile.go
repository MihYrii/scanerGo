package profiles

import (
	"errors"
	"fmt"
	"strings"

	"eanscanner/internal/barcode"
)

// Kind separates scanner profiles from GS1 format profiles. Product-group
// profiles are intentionally not implemented (user decision 2026-12-03).
type Kind string

const (
	KindScanner Kind = "scanner"
	KindGS1     Kind = "gs1"
)

var (
	ErrInvalidProfile = errors.New("profiles: invalid profile")
	ErrNotFound       = errors.New("profiles: profile not found")
	ErrBuiltin        = errors.New("profiles: builtin profile is read-only")
)

// AI describes one GS1 Application Identifier.
type AI struct {
	AI          string `json:"ai"`
	Title       string `json:"title,omitempty"`
	FixedLength int    `json:"fixed_length,omitempty"`
	MinLength   int    `json:"min_length,omitempty"`
	MaxLength   int    `json:"max_length,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Charset     string `json:"charset,omitempty"` // digits, alnum, any
	Variable    bool   `json:"variable,omitempty"`
}

func (a AI) IsVariable() bool { return a.Variable || a.FixedLength == 0 }

// SerialParams mirrors serial settings for scanner profiles. PTY cannot
// reproduce physical UART parameters; they are metadata/display only.
type SerialParams struct {
	Baud        int    `json:"baud,omitempty"`
	DataBits    int    `json:"data_bits,omitempty"`
	Parity      string `json:"parity,omitempty"`
	StopBits    int    `json:"stop_bits,omitempty"`
	FlowControl string `json:"flow_control,omitempty"`
}

type Profile struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Kind       Kind         `json:"kind"`
	Version    string       `json:"version"`
	Source     string       `json:"source"`
	AIs        []AI         `json:"ais,omitempty"`
	Prefix     []byte       `json:"prefix,omitempty"`
	Suffix     []byte       `json:"suffix,omitempty"`
	Terminator string       `json:"terminator,omitempty"`
	Serial     SerialParams `json:"serial,omitempty"`
	Builtin    bool         `json:"-"`
}

func (p Profile) Clone() Profile {
	p.AIs = append([]AI(nil), p.AIs...)
	p.Prefix = append([]byte(nil), p.Prefix...)
	p.Suffix = append([]byte(nil), p.Suffix...)
	return p
}

func ValidateProfile(p Profile) error {
	var errs []error
	if strings.TrimSpace(p.ID) == "" {
		errs = append(errs, fmt.Errorf("%w: empty id", ErrInvalidProfile))
	}
	if strings.TrimSpace(p.Name) == "" {
		errs = append(errs, fmt.Errorf("%w: empty name", ErrInvalidProfile))
	}
	switch p.Kind {
	case KindScanner, KindGS1:
	default:
		errs = append(errs, fmt.Errorf("%w: unsupported kind %q (product groups are not implemented)", ErrInvalidProfile, p.Kind))
	}
	if strings.TrimSpace(p.Version) == "" {
		errs = append(errs, fmt.Errorf("%w: empty version", ErrInvalidProfile))
	}
	if strings.TrimSpace(p.Source) == "" {
		errs = append(errs, fmt.Errorf("%w: empty source", ErrInvalidProfile))
	}
	if p.Kind == KindGS1 && len(p.AIs) == 0 {
		errs = append(errs, fmt.Errorf("%w: GS1 profile needs at least one AI", ErrInvalidProfile))
	}
	seen := make(map[string]struct{}, len(p.AIs))
	for i, ai := range p.AIs {
		if !validAICode(ai.AI) {
			errs = append(errs, fmt.Errorf("%w: AI #%d has invalid code %q", ErrInvalidProfile, i, ai.AI))
		}
		if _, ok := seen[ai.AI]; ok {
			errs = append(errs, fmt.Errorf("%w: duplicate AI %s", ErrInvalidProfile, ai.AI))
		}
		seen[ai.AI] = struct{}{}
		if ai.FixedLength <= 0 {
			if ai.MinLength <= 0 && ai.MaxLength <= 0 {
				errs = append(errs, fmt.Errorf("%w: AI %s needs fixed or min/max length", ErrInvalidProfile, ai.AI))
			}
			if ai.MaxLength > 0 && ai.MinLength > ai.MaxLength {
				errs = append(errs, fmt.Errorf("%w: AI %s min greater than max", ErrInvalidProfile, ai.AI))
			}
		}
		switch ai.Charset {
		case "", "digits", "alnum", "any":
		default:
			errs = append(errs, fmt.Errorf("%w: AI %s has unsupported charset %q", ErrInvalidProfile, ai.AI, ai.Charset))
		}
	}
	switch p.Terminator {
	case "", "none", "cr", "lf", "crlf":
	default:
		errs = append(errs, fmt.Errorf("%w: invalid terminator %q", ErrInvalidProfile, p.Terminator))
	}
	return errors.Join(errs...)
}

func validAICode(s string) bool {
	if len(s) < 2 || len(s) > 4 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func validCharset(data []byte, charset string) bool {
	for _, c := range data {
		switch charset {
		case "digits":
			if c < '0' || c > '9' {
				return false
			}
		case "alnum":
			if !(c >= '0' && c <= '9') && !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') {
				return false
			}
		}
	}
	return true
}

// genericAIs is a GS1-standard subset used when no profile is selected. It is
// deliberately not a product-group table and makes no claim about any
// particular marking group.
func genericAIs() []AI {
	fixed := func(ai, title string, n int) AI { return AI{AI: ai, Title: title, FixedLength: n, Charset: "digits"} }
	variable := func(ai, title string, min, max int) AI {
		return AI{AI: ai, Title: title, Variable: true, MinLength: min, MaxLength: max, Charset: "any"}
	}
	return []AI{
		fixed("00", "SSCC", 18),
		fixed("01", "GTIN", 14),
		fixed("02", "CONTENT", 14),
		variable("10", "BATCH/LOT", 1, 20),
		fixed("11", "PROD DATE", 6),
		fixed("12", "DUE DATE", 6),
		fixed("13", "PACK DATE", 6),
		fixed("15", "BEST BEFORE", 6),
		fixed("17", "EXPIRY", 6),
		fixed("20", "VARIANT", 2),
		variable("21", "SERIAL", 1, 20),
		variable("22", "CPV", 1, 20),
		variable("30", "VAR COUNT", 1, 8),
		variable("37", "COUNT", 1, 8),
		{AI: "90", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "91", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "92", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "93", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "94", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "95", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "96", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "97", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "98", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "99", Title: "INTERNAL", Variable: true, MinLength: 1, MaxLength: 90, Charset: "any"},
		{AI: "240", Title: "ADDITIONAL ID", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "241", Title: "CUST PART NO", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "242", Title: "MTO VARIANT", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "250", Title: "SECONDARY SERIAL", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "251", Title: "REFERENCE", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "400", Title: "ORDER NO", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "401", Title: "GINC", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "402", Title: "GSIN", FixedLength: 17, Charset: "digits"},
		{AI: "403", Title: "ROUTE", Variable: true, MinLength: 1, MaxLength: 30, Charset: "any"},
		{AI: "410", Title: "SHIP TO LOC", FixedLength: 13, Charset: "digits"},
		{AI: "411", Title: "BILL TO", FixedLength: 13, Charset: "digits"},
		{AI: "412", Title: "PURCHASE FROM", FixedLength: 13, Charset: "digits"},
		{AI: "413", Title: "SHIP FOR LOC", FixedLength: 13, Charset: "digits"},
		{AI: "414", Title: "LOC NO", FixedLength: 13, Charset: "digits"},
		{AI: "415", Title: "PAY TO", FixedLength: 13, Charset: "digits"},
		{AI: "416", Title: "PROD LOC", FixedLength: 13, Charset: "digits"},
		{AI: "417", Title: "PARTY", FixedLength: 13, Charset: "digits"},
		{AI: "420", Title: "SHIP TO POST", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "421", Title: "SHIP TO POST", Variable: true, MinLength: 1, MaxLength: 15, Charset: "any"},
		{AI: "422", Title: "ORIGIN", FixedLength: 3, Charset: "digits"},
		{AI: "423", Title: "COUNTRY INITIAL", Variable: true, MinLength: 1, MaxLength: 15, Charset: "digits"},
		{AI: "424", Title: "COUNTRY PROCESS", FixedLength: 3, Charset: "digits"},
		{AI: "425", Title: "COUNTRY DISASSEMBLY", FixedLength: 3, Charset: "digits"},
		{AI: "426", Title: "COUNTRY FULL PROCESS", FixedLength: 3, Charset: "digits"},
		{AI: "427", Title: "COUNTRY SUBDIVISION", Variable: true, MinLength: 1, MaxLength: 3, Charset: "any"},
		{AI: "710", Title: "NHRN PZN", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "711", Title: "NHRN CIP", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "712", Title: "NHRN CN", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "713", Title: "NHRN DRN", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "714", Title: "NHRN AIM", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "715", Title: "NHRN NDC", Variable: true, MinLength: 1, MaxLength: 20, Charset: "any"},
		{AI: "8005", Title: "PRICE PER UNIT", FixedLength: 6, Charset: "digits"},
		{AI: "8018", Title: "SERV PROV", FixedLength: 18, Charset: "digits"},
	}
}

func lookupAI(p *Profile, code string) (AI, bool) {
	if p != nil {
		for _, ai := range p.AIs {
			if ai.AI == code {
				return ai, true
			}
		}
		return AI{}, false
	}
	for _, ai := range genericAIs() {
		if ai.AI == code {
			return ai, true
		}
	}
	return AI{}, false
}

func (p Profile) AICodeSet() map[string]int {
	out := make(map[string]int, len(p.AIs))
	for i, ai := range p.AIs {
		out[ai.AI] = i
	}
	return out
}

func (p Profile) Type() barcode.Type {
	if p.Kind == KindGS1 {
		return barcode.TypeGS1DataMatrix
	}
	return barcode.TypeDataMatrix
}
