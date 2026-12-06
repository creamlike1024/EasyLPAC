package settings

// The settings file.
//
// FileName keeps, as a JSON object, the settings the user changed from
// their defaults: a setting left out has its default, so that a later
// version's better default reaches those who never changed it. The debug
// options are never kept: logging raw APDUs and HTTP is for one run.
//
// "version" is the format's. A setting a later version adds leaves it
// alone: an earlier version ignores what it doesn't know, and drops it
// when it writes the file again. A change an earlier version would
// misread (a setting renamed, its meaning changed) makes it the next one;
// Load is then to move older files to it, a version at a time, keeping
// the original as settings.v<N>.json. A file of a version later than Version
// is left alone: Load gives the defaults and its Store writes nothing.
//
// A setting that is not what it should be (the wrong type, a value out of
// range) falls back to its default alone. A file that is not a JSON
// object of a known version is moved aside, as settings.json.corrupt-<time>,
// and the defaults are used.

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"EasyLPAC/internal/transport/at"
)

// FileName is the settings file's name, in the app's data directory.
const FileName = "settings.json"

// Version is the version of the file's format this build reads and writes.
const Version = 1

// Store writes the settings back to the file Load read.
type Store struct {
	path     string
	defaults *Config
	// readOnly is set when the file could not be read, or is of a later
	// version: writing would lose what it holds.
	readOnly bool
	// last is what was last written, to skip writing the same again.
	last []byte
}

// Load returns the settings kept in the file at path over the defaults,
// and the Store that keeps them there. supported are the backends of
// this platform, the first being the default. The problems Load met are
// for the log: none stops it, and a missing file is none.
func Load(path string, supported []string) (*Config, *Store, []error) {
	defaults := platformDefault(supported)
	cfg := platformDefault(supported)
	s := &Store{path: path, defaults: defaults}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, s, nil
	}
	if err != nil {
		s.readOnly = true
		return cfg, s, []error{fmt.Errorf("settings: %w; changes will not be saved", bare(err))}
	}
	var top map[string]json.RawMessage
	var version int
	switch {
	case json.Unmarshal(data, &top) != nil || top == nil,
		json.Unmarshal(top["version"], &version) != nil || version < 1:
		return cfg, s, []error{s.moveAside()}
	case version > Version:
		s.readOnly = true
		return cfg, s, []error{fmt.Errorf("settings: the file is of a later version (%d); using defaults, and changes will not be saved", version)}
	}
	d := decoder{}
	d.apply(cfg, top, supported)
	return cfg, s, d.problems
}

func platformDefault(supported []string) *Config {
	c := Default()
	if len(supported) > 0 {
		c.Backend = supported[0]
	}
	return c
}

// moveAside renames a file Load can't make sense of, so that the next
// write doesn't lose it.
func (s *Store) moveAside() error {
	aside := s.path + ".corrupt-" + time.Now().Format("20060102-150405")
	if err := os.Rename(s.path, aside); err != nil {
		s.readOnly = true
		return fmt.Errorf("settings: the file is not valid and could not be moved aside (%w); using defaults, and changes will not be saved", bare(err))
	}
	return fmt.Errorf("settings: the file is not valid; moved it to %s and using defaults", filepath.Base(aside))
}

// Save writes cfg to the file. It is a no-op on a nil or read-only Store,
// or when nothing changed since the last write. Not safe for concurrent
// use: the app calls it from the UI thread.
func (s *Store) Save(cfg *Config) error {
	if s == nil || s.readOnly {
		return nil
	}
	data := encode(cfg, s.defaults)
	if bytes.Equal(data, s.last) {
		return nil
	}
	if err := writeFile(s.path, data); err != nil {
		return fmt.Errorf("settings: %w", bare(err))
	}
	s.last = data
	return nil
}

// bare drops the paths of file errors, which name the user's home: the
// log may be shared.
func bare(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	case errors.As(err, &le):
		return fmt.Errorf("%s: %w", le.Op, le.Err)
	}
	return err
}

// writeFile replaces path with data at once: a crash leaves the old file
// or the new one, never a part.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.tmp") // 0600
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// The file's format, version 1. Pointers leave a default out.
type fileV1 struct {
	Version         int                   `json:"version"`
	AID             *string               `json:"aid,omitempty"`
	Backend         *string               `json:"backend,omitempty"`
	AutoNotify      *bool                 `json:"autoNotify,omitempty"`
	HideIdentifiers *bool                 `json:"hideIdentifiers,omitempty"`
	Theme           *string               `json:"theme,omitempty"`
	Backends        map[string]*backendV1 `json:"backends,omitempty"`
}

type backendV1 struct {
	Device             *string  `json:"device,omitempty"`
	TerminalCapability *bool    `json:"terminalCapability,omitempty"`
	PPS                *bool    `json:"pps,omitempty"`
	Baud               *int     `json:"baud,omitempty"`
	Mode               *string  `json:"mode,omitempty"`
	RefreshOnSwitch    *bool    `json:"refreshOnSwitch,omitempty"`
	InitCommands       []string `json:"initCommands,omitempty"`
}

func (b *backendV1) empty() bool {
	return b.Device == nil && b.TerminalCapability == nil && b.PPS == nil && b.Baud == nil &&
		b.Mode == nil && b.RefreshOnSwitch == nil && b.InitCommands == nil
}

func ptr[T any](v T) *T { return &v }

// encode gives the file of cfg: what differs from d.
func encode(cfg, d *Config) []byte {
	f := fileV1{Version: Version}
	if !strings.EqualFold(cfg.AID, d.AID) {
		f.AID = ptr(strings.ToUpper(cfg.AID))
	}
	if cfg.Backend != d.Backend {
		f.Backend = ptr(cfg.Backend)
	}
	if cfg.AutoNotify != d.AutoNotify {
		f.AutoNotify = ptr(cfg.AutoNotify)
	}
	if cfg.HideIdentifiers != d.HideIdentifiers {
		f.HideIdentifiers = ptr(cfg.HideIdentifiers)
	}
	if cfg.Theme != "" && cfg.Theme != d.Theme {
		f.Theme = ptr(cfg.Theme)
	}
	for id, b := range cfg.Backends {
		db := d.Backends[id]
		e := &backendV1{}
		if b.Remembered != "" {
			e.Device = ptr(b.Remembered)
		}
		if b.DisableTerminalCapability != db.DisableTerminalCapability {
			e.TerminalCapability = ptr(!b.DisableTerminalCapability)
		}
		if b.NoPPS != db.NoPPS {
			e.PPS = ptr(!b.NoPPS)
		}
		if b.Baud != 0 && b.Baud != db.Baud {
			e.Baud = ptr(b.Baud)
		}
		if atMode(b.ATMode) != atMode(db.ATMode) {
			e.Mode = ptr(atMode(b.ATMode))
		}
		if b.RefreshOnSwitch != db.RefreshOnSwitch {
			e.RefreshOnSwitch = ptr(b.RefreshOnSwitch)
		}
		if len(b.InitCommands) > 0 && !slices.Equal(b.InitCommands, db.InitCommands) {
			e.InitCommands = b.InitCommands
		}
		if !e.empty() {
			if f.Backends == nil {
				f.Backends = map[string]*backendV1{}
			}
			f.Backends[id] = e
		}
	}
	data, _ := json.MarshalIndent(f, "", "  ") // cannot fail
	return append(data, '\n')
}

func atMode(m string) string {
	if m == "" {
		return ATModeCCHO
	}
	return m
}

// decoder reads the settings of a file one by one, so that a bad one
// costs only itself.
type decoder struct {
	problems []error
}

// field decodes m[key] into a T that ok accepts, reporting whether it
// did. A missing key is no problem; a bad value is.
func field[T any](d *decoder, m map[string]json.RawMessage, path, key string, ok func(T) bool) (T, bool) {
	var v T
	raw, found := m[key]
	if !found {
		return v, false
	}
	if err := json.Unmarshal(raw, &v); err != nil || string(raw) == "null" || (ok != nil && !ok(v)) {
		d.problems = append(d.problems, fmt.Errorf("settings: %s%s is not valid; using its default", path, key))
		var zero T
		return zero, false
	}
	return v, true
}

func (d *decoder) apply(cfg *Config, top map[string]json.RawMessage, supported []string) {
	if v, ok := field(d, top, "", "aid", validAID); ok {
		cfg.AID = strings.ToUpper(v)
	}
	if v, ok := field(d, top, "", "backend", func(s string) bool { return slices.Contains(supported, s) }); ok {
		cfg.Backend = v
	}
	if v, ok := field[bool](d, top, "", "autoNotify", nil); ok {
		cfg.AutoNotify = v
	}
	if v, ok := field[bool](d, top, "", "hideIdentifiers", nil); ok {
		cfg.HideIdentifiers = v
	}
	if v, ok := field(d, top, "", "theme", func(s string) bool {
		return s == ThemeSystem || s == ThemeLight || s == ThemeDark
	}); ok {
		cfg.Theme = v
	}
	backends, _ := field[map[string]json.RawMessage](d, top, "", "backends", nil)
	for _, id := range []string{BackendPCSC, BackendCCID, BackendAT} {
		raw, found := backends[id]
		if !found {
			continue
		}
		path := "backends." + id + "."
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			d.problems = append(d.problems, fmt.Errorf("settings: %s is not valid; using its defaults", strings.TrimSuffix(path, ".")))
			continue
		}
		b := cfg.Backends[id]
		if v, ok := field(d, m, path, "device", func(s string) bool { return s != "" }); ok {
			b.Remembered = v
		}
		if v, ok := field[bool](d, m, path, "terminalCapability", nil); ok {
			b.DisableTerminalCapability = !v
		}
		if v, ok := field[bool](d, m, path, "pps", nil); ok {
			b.NoPPS = !v
		}
		if v, ok := field(d, m, path, "baud", func(n int) bool { return slices.Contains(BaudRates, n) }); ok {
			b.Baud = v
		}
		if v, ok := field(d, m, path, "mode", func(s string) bool { return s == ATModeCCHO || s == ATModeCSIM }); ok {
			b.ATMode = v
		}
		if v, ok := field[bool](d, m, path, "refreshOnSwitch", nil); ok {
			b.RefreshOnSwitch = v
		}
		// One command that can't be sent drops them all: a part of what
		// the user set up may leave the modem in a state they didn't mean.
		if v, ok := field(d, m, path, "initCommands", func(cmds []string) bool {
			for _, c := range cmds {
				if at.ValidateInitCommand(c) != nil {
					return false
				}
			}
			return true
		}); ok && len(v) > 0 {
			b.InitCommands = v
		}
		cfg.Backends[id] = b
	}
}

// validAID reports whether s is an ISD-R AID: 16 bytes in hex.
func validAID(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 16
}
