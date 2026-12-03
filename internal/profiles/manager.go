package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"eanscanner/internal/barcode"
	"eanscanner/internal/storage"
)

// Manager owns built-in and user profiles. User profiles are stored as JSON in
// dir; built-in profiles are read-only.
type Manager struct {
	mu       sync.RWMutex
	dir      string
	items    map[string]Profile
	warnings []error
}

func NewManager(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("profiles: create dir: %w", err)
	}
	m := &Manager{dir: dir, items: make(map[string]Profile)}
	for _, p := range builtinProfiles() {
		m.items[p.ID] = p
	}
	m.loadUserProfiles()
	return m, nil
}

func (m *Manager) loadUserProfiles() {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		m.warnings = append(m.warnings, fmt.Errorf("profiles: read dir: %w", err))
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(m.dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			m.warnings = append(m.warnings, fmt.Errorf("profiles: read %s: %w", entry.Name(), err))
			continue
		}
		var p Profile
		if err := json.Unmarshal(raw, &p); err != nil {
			m.warnings = append(m.warnings, fmt.Errorf("profiles: parse %s: %w", entry.Name(), err))
			continue
		}
		p.Builtin = false
		if err := ValidateProfile(p); err != nil {
			m.warnings = append(m.warnings, fmt.Errorf("profiles: %s: %w", entry.Name(), err))
			continue
		}
		if _, exists := m.items[p.ID]; exists {
			m.warnings = append(m.warnings, fmt.Errorf("profiles: %s duplicates profile id %s", entry.Name(), p.ID))
			continue
		}
		m.items[p.ID] = p
	}
}

func (m *Manager) Warnings() []error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]error(nil), m.warnings...)
}

// List returns profiles of the requested kind; an empty kind returns all.
func (m *Manager) List(kind Kind) []Profile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Profile, 0, len(m.items))
	for _, p := range m.items {
		if kind == "" || p.Kind == kind {
			out = append(out, p.Clone())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (m *Manager) Get(id string) (Profile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.items[id]
	return p.Clone(), ok
}

func (m *Manager) Upsert(p Profile) error {
	p.Builtin = false
	if err := ValidateProfile(p); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.items[p.ID]; ok && existing.Builtin {
		return fmt.Errorf("%w: %s", ErrBuiltin, p.ID)
	}
	if err := storage.AtomicWriteFile(m.filePath(p.ID), mustJSON(p), 0o600); err != nil {
		return err
	}
	m.items[p.ID] = p.Clone()
	return nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.items[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if p.Builtin {
		return fmt.Errorf("%w: %s", ErrBuiltin, id)
	}
	if err := os.Remove(m.filePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("profiles: delete %s: %w", id, err)
	}
	delete(m.items, id)
	return nil
}

func (m *Manager) Import(path string) (Profile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, fmt.Errorf("profiles: read import: %w", err)
	}
	var p Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return Profile{}, fmt.Errorf("profiles: parse import: %w", err)
	}
	p.Builtin = false
	if p.ID == "" {
		p.ID = barcode.NewID()
	}
	if err := ValidateProfile(p); err != nil {
		return Profile{}, err
	}
	if err := m.Upsert(p); err != nil {
		return Profile{}, err
	}
	return p.Clone(), nil
}

func (m *Manager) Export(id, path string) error {
	p, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return storage.AtomicWriteFile(path, mustJSON(p), 0o600)
}

func (m *Manager) filePath(id string) string {
	return filepath.Join(m.dir, safeFileName(id)+".json")
}

func safeFileName(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "profile"
	}
	return b.String()
}

func mustJSON(v any) []byte {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return append(raw, '\n')
}
