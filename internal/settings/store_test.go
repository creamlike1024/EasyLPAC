package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var desktop = []string{BackendPCSC, BackendAT}

func load(t *testing.T, path string, supported []string) (*Config, *Store, []error) {
	t.Helper()
	return Load(path, supported)
}

func writeSettings(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMissingFileGivesPlatformDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg, _, problems := load(t, path, []string{BackendCCID})
	want := Default()
	want.Backend = BackendCCID
	if len(problems) != 0 || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got %+v, problems %v", cfg, problems)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("loading must not create the file")
	}
}

// Defaults are left out of the file, so that a later default reaches
// those who never changed the setting.
func TestOnlyChangesAreWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg, s, _ := load(t, path, desktop)
	cfg.DebugAPDU, cfg.DebugHTTP = true, true // never kept
	at := cfg.Backends[BackendAT]
	at.Baud = DefaultATBaud
	at.Timeout = DefaultATTimeout
	cfg.Backends[BackendAT] = at
	if err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := strings.TrimSpace(string(data)); got != "{\n  \"version\": 1\n}" {
		t.Fatalf("file %s", got)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg, s, _ := load(t, path, desktop)
	cfg.AID = strings.ToLower(AID5ber)
	cfg.Backend = BackendAT
	cfg.AutoNotify = false
	cfg.HideIdentifiers = true
	cfg.Theme = ThemeDark
	cfg.Backends[BackendPCSC] = Backend{Reader: "ACS ACR38U 00 00", Remembered: "ACS ACR38U 00 00", DisableTerminalCapability: true}
	cfg.Backends[BackendAT] = Backend{
		Baud: 9600, Timeout: DefaultATTimeout, ATMode: ATModeCSIM, RefreshOnSwitch: true,
		InitCommands: []string{"AT+CMEE=2", "AT+CFUN=1"}, Remembered: "/dev/ttyUSB2",
	}
	cfg.Backends[BackendCCID] = Backend{NoPPS: true, Remembered: "usb:072f:90cc"}
	if err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, _, problems := load(t, path, desktop)
	want := *cfg
	want.AID = AID5ber
	want.Backends = map[string]Backend{
		// The choice itself is not kept: a launch chooses no device.
		BackendPCSC: {Remembered: "ACS ACR38U 00 00", DisableTerminalCapability: true},
		BackendAT:   cfg.Backends[BackendAT],
		BackendCCID: cfg.Backends[BackendCCID],
	}
	if len(problems) != 0 || !reflect.DeepEqual(got, &want) {
		t.Fatalf("got  %+v\nwant %+v\nproblems %v", got, &want, problems)
	}
}

// A bad setting costs only itself.
func TestBadSettingFallsBackAlone(t *testing.T) {
	path := writeSettings(t, `{
		"version": 1,
		"aid": "nothex",
		"autoNotify": "no",
		"hideIdentifiers": true,
		"theme": "sepia",
		"backend": "ccid",
		"backends": {
			"at": {"baud": 1234, "mode": "csim", "initCommands": ["AT+CMEE=2", "reboot"], "device": "COM5"},
			"pcsc": "reader",
			"ccid": {"pps": null}
		}
	}`)
	cfg, _, problems := load(t, path, desktop)
	want := Default()
	want.HideIdentifiers = true
	want.Backends[BackendAT] = Backend{Baud: DefaultATBaud, Timeout: DefaultATTimeout, ATMode: ATModeCSIM, Remembered: "COM5"}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("got  %+v\nwant %+v", cfg, want)
	}
	// aid, autoNotify, theme, backend (not on this platform), baud,
	// initCommands, pcsc, pps.
	if len(problems) != 8 {
		t.Fatalf("%d problems: %v", len(problems), problems)
	}
}

func TestUnknownSettingsIgnored(t *testing.T) {
	path := writeSettings(t, `{"version": 1, "fromTheFuture": 1, "backends": {"nfc": {}, "pcsc": {"x": 1, "pps": false}}}`)
	cfg, _, problems := load(t, path, desktop)
	if len(problems) != 0 || !cfg.Backends[BackendPCSC].NoPPS {
		t.Fatalf("got %+v, problems %v", cfg, problems)
	}
}

// A file that is not JSON, or has no version, is moved aside, not lost.
func TestInvalidFileMovedAside(t *testing.T) {
	for _, content := range []string{`{"version": 1,`, `[]`, `null`, `{"aid": "x"}`, `{"version": 0}`, `{"version": "1"}`} {
		path := writeSettings(t, content)
		cfg, s, problems := load(t, path, desktop)
		if len(problems) != 1 || !reflect.DeepEqual(cfg, Default()) {
			t.Fatalf("%s: got %+v, problems %v", content, cfg, problems)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s: not moved", content)
		}
		aside, _ := filepath.Glob(path + ".corrupt-*")
		if len(aside) != 1 {
			t.Fatalf("%s: aside %v", content, aside)
		}
		if data, _ := os.ReadFile(aside[0]); string(data) != content {
			t.Fatalf("%s: aside holds %q", content, data)
		}
		cfg.HideIdentifiers = true
		if err := s.Save(cfg); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s: a new file must be written: %v", content, err)
		}
	}
}

// A later version's file is not this build's to change.
func TestLaterVersionLeftAlone(t *testing.T) {
	content := `{"version": 2, "aid": "A0000005591010FFFFFFFF8900050500"}`
	path := writeSettings(t, content)
	cfg, s, problems := load(t, path, desktop)
	if len(problems) != 1 || !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v, problems %v", cfg, problems)
	}
	cfg.HideIdentifiers = true
	if err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != content {
		t.Fatalf("file changed: %s", data)
	}
}

func TestUnreadableFileLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.Mkdir(path, 0o700); err != nil { // reading a directory fails
		t.Fatal(err)
	}
	cfg, s, problems := load(t, path, desktop)
	if len(problems) != 1 || strings.Contains(problems[0].Error(), path) {
		t.Fatalf("problems %v", problems)
	}
	cfg.HideIdentifiers = true
	if err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.IsDir() {
		t.Fatal("replaced")
	}
}

func TestSaveFailureNamesNoPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing", "deeper", FileName)
	cfg, s, _ := load(t, path, desktop)
	if err := os.WriteFile(filepath.Join(dir, "missing"), nil, 0o600); err != nil { // a file in the way
		t.Fatal(err)
	}
	cfg.HideIdentifiers = true
	err := s.Save(cfg)
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("err %v", err)
	}
	var nilStore *Store
	if err := nilStore.Save(cfg); err != nil {
		t.Fatal(err)
	}
}
