package barcode

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Type is the supported barcode symbology.
type Type string

const (
	TypeEAN8          Type = "EAN8"
	TypeEAN13         Type = "EAN13"
	TypeDataMatrix    Type = "DATAMATRIX"
	TypeGS1DataMatrix Type = "GS1_DATAMATRIX"
)

var (
	ErrInvalidType    = errors.New("barcode: invalid type")
	ErrNotFound       = errors.New("barcode: not found")
	ErrDuplicateID    = errors.New("barcode: duplicate id")
	ErrEmptyID        = errors.New("barcode: empty id")
	ErrInvalidPayload = errors.New("barcode: invalid payload")
)

// Barcode is a single stored code. Payload is always kept as raw bytes.
type Barcode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        Type   `json:"type"`
	Payload     []byte `json:"payload"`
	Description string `json:"description,omitempty"`
	ProfileID   string `json:"profile_id,omitempty"`
}

// ParseType accepts the canonical constants (case-insensitive).
func ParseType(s string) (Type, error) {
	switch t := Type(strings.ToUpper(strings.TrimSpace(s))); t {
	case TypeEAN8, TypeEAN13, TypeDataMatrix, TypeGS1DataMatrix:
		return t, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidType, s)
	}
}

func (t Type) Valid() bool {
	switch t {
	case TypeEAN8, TypeEAN13, TypeDataMatrix, TypeGS1DataMatrix:
		return true
	}
	return false
}

func (t Type) IsEAN() bool { return t == TypeEAN8 || t == TypeEAN13 }

func (t Type) IsDataMatrix() bool { return t == TypeDataMatrix || t == TypeGS1DataMatrix }

func (t Type) IsGS1() bool { return t == TypeGS1DataMatrix }

// NewID returns a random UUID v4 string. No external dependency is needed.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is not recoverable for ID generation; fall back
		// to a zero ID so callers still get a deterministic, unique-enough
		// value instead of a panic.
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var dst [36]byte
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst[:])
}

// New creates a barcode with a fresh ID.
func New(name string, typ Type, payload []byte) Barcode {
	return Barcode{
		ID:      NewID(),
		Name:    name,
		Type:    typ,
		Payload: append([]byte(nil), payload...),
	}
}

// Clone makes a deep copy, including the payload.
func (b Barcode) Clone() Barcode {
	b.Payload = append([]byte(nil), b.Payload...)
	return b
}

// ValidateEAN validates length, digits and (optionally) the check digit.
func ValidateEAN(payload []byte, typ Type, checkDigit bool) error {
	want := 0
	switch typ {
	case TypeEAN8:
		want = 8
	case TypeEAN13:
		want = 13
	default:
		return fmt.Errorf("%w: %s is not an EAN type", ErrInvalidType, typ)
	}
	if len(payload) != want {
		return fmt.Errorf("%w: EAN-%d must contain %d digits, got %d", ErrInvalidPayload, want, want, len(payload))
	}
	for i, c := range payload {
		if c < '0' || c > '9' {
			return fmt.Errorf("%w: EAN-%d contains non-digit at position %d", ErrInvalidPayload, want, i)
		}
	}
	if !checkDigit {
		return nil
	}
	got, err := EANCheckDigit(payload[:len(payload)-1])
	if err != nil {
		return err
	}
	if payload[len(payload)-1] != got {
		return fmt.Errorf("%w: EAN-%d check digit is %d, want %d", ErrInvalidPayload, want, payload[len(payload)-1]-'0', got-'0')
	}
	return nil
}

// EANCheckDigit computes the GS1 check digit for a body of digits.
func EANCheckDigit(body []byte) (byte, error) {
	if len(body) == 0 {
		return 0, fmt.Errorf("%w: empty EAN body", ErrInvalidPayload)
	}
	sum := 0
	weight := 3
	for i := len(body) - 1; i >= 0; i-- {
		c := body[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%w: EAN body contains non-digit", ErrInvalidPayload)
		}
		sum += int(c-'0') * weight
		if weight == 3 {
			weight = 1
		} else {
			weight = 3
		}
	}
	return byte('0' + (10-sum%10)%10), nil
}

// Manager owns the in-memory barcode list. Persistence is handled by storage
// and the app; the manager only guarantees copies and stable IDs.
type Manager struct {
	mu    sync.RWMutex
	items []Barcode
}

func NewManager(items []Barcode) *Manager {
	m := &Manager{}
	seen := make(map[string]struct{}, len(items))
	for _, b := range items {
		if !b.Type.Valid() {
			continue
		}
		if b.ID == "" {
			b.ID = NewID()
		}
		if _, ok := seen[b.ID]; ok {
			b.ID = NewID()
		}
		seen[b.ID] = struct{}{}
		m.items = append(m.items, b.Clone())
	}
	return m
}

func (m *Manager) List() []Barcode {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Barcode, len(m.items))
	for i, b := range m.items {
		out[i] = b.Clone()
	}
	return out
}

func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.items)
}

func (m *Manager) Get(id string) (Barcode, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.items {
		if b.ID == id {
			return b.Clone(), true
		}
	}
	return Barcode{}, false
}

func (m *Manager) Add(b Barcode) (Barcode, error) {
	if b.ID == "" {
		b.ID = NewID()
	}
	if !b.Type.Valid() {
		return Barcode{}, fmt.Errorf("%w: %s", ErrInvalidType, b.Type)
	}
	b = b.Clone()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.items {
		if existing.ID == b.ID {
			return Barcode{}, fmt.Errorf("%w: %s", ErrDuplicateID, b.ID)
		}
	}
	m.items = append(m.items, b)
	return b.Clone(), nil
}

func (m *Manager) Update(b Barcode) error {
	if b.ID == "" {
		return ErrEmptyID
	}
	if !b.Type.Valid() {
		return fmt.Errorf("%w: %s", ErrInvalidType, b.Type)
	}
	b = b.Clone()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].ID == b.ID {
			m.items[i] = b
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrNotFound, b.ID)
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].ID == id {
			m.items = append(m.items[:i], m.items[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrNotFound, id)
}

func (m *Manager) Copy(id string) (Barcode, error) {
	src, ok := m.Get(id)
	if !ok {
		return Barcode{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	name := strings.TrimSpace(src.Name)
	if name == "" {
		name = "copy"
	} else {
		name += " (copy)"
	}
	return m.Add(Barcode{
		Name:        name,
		Type:        src.Type,
		Payload:     src.Payload,
		Description: src.Description,
		ProfileID:   src.ProfileID,
	})
}

func (m *Manager) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = nil
}

func (m *Manager) ReplaceAll(items []Barcode) error {
	seen := make(map[string]struct{}, len(items))
	next := make([]Barcode, 0, len(items))
	for _, b := range items {
		if b.ID == "" {
			b.ID = NewID()
		}
		if !b.Type.Valid() {
			return fmt.Errorf("%w: %s", ErrInvalidType, b.Type)
		}
		if _, ok := seen[b.ID]; ok {
			return fmt.Errorf("%w: %s", ErrDuplicateID, b.ID)
		}
		seen[b.ID] = struct{}{}
		next = append(next, b.Clone())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = next
	return nil
}

// Key is the duplicate-detection key used by importers: type + exact payload.
func Key(typ Type, payload []byte) string {
	return string(typ) + "\x00" + string(payload)
}

func (m *Manager) FindByKey(typ Type, payload []byte) (Barcode, bool) {
	key := Key(typ, payload)
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.items {
		if Key(b.Type, b.Payload) == key {
			return b.Clone(), true
		}
	}
	return Barcode{}, false
}
