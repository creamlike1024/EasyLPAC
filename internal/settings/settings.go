// Package settings holds the application's settings. A launch starts
// from Default with what the settings file kept (Load) laid over it, and
// with no device chosen: the device each backend last used is
// Backend.Remembered, which the app chooses again only when it finds it.
package settings

import "EasyLPAC/internal/transport"

// Backend identifiers.
const (
	BackendPCSC = "pcsc"
	BackendAT   = "at"
	BackendCCID = "ccid"
)

// Defaults.
const (
	DefaultAID       = "A0000005591010FFFFFFFF8900000100"
	DefaultATBaud    = 115200
	DefaultATTimeout = 60 // seconds, modem-side APDU execution
)

// AID presets shipped with the application.
const (
	AIDDefault = "A0000005591010FFFFFFFF8900000100"
	AID5ber    = "A0000005591010FFFFFFFF8900050500"
	AIDESIMme  = "A0000005591010000000008900000300"
	AIDXesim   = "A0000005591010FFFFFFFF8900000177"
)

// Backend holds the per-backend settings. Fields are the union of all
// backend options; a backend uses only its own fields.
type Backend struct {
	// Reader is the exact PC/SC reader name (pcsc), or the USB device's
	// name (ccid).
	Reader string
	// Port is the serial port path (at).
	Port string
	// Baud is the serial baud rate (at).
	Baud int
	// Timeout is the data-command timeout in seconds (at).
	Timeout int
	// DisableTerminalCapability skips the TERMINAL CAPABILITY
	// announcement (pcsc, ccid).
	DisableTerminalCapability bool
	// NoPPS keeps the card at the default rate (ccid).
	NoPPS bool
	// ATMode is how APDUs reach the card (at): ATModeCCHO, the default
	// when empty, or ATModeCSIM.
	ATMode string
	// RefreshOnSwitch requests the refresh when enabling or disabling
	// a profile (at).
	RefreshOnSwitch bool
	// InitCommands are sent before the capability probes (at).
	InitCommands []string
	// Remembered is the device the user last chose, kept across
	// launches: the device's transport.Device.StableID. It is not a
	// choice: Reader and Port are.
	Remembered string
}

// AT modes (Backend.ATMode), as transport names them.
const (
	ATModeCCHO = transport.ATModeCCHO
	ATModeCSIM = transport.ATModeCSIM
)

// Config is the settings of the current run.
type Config struct {
	AID        string
	Backend    string
	Backends   map[string]Backend
	AutoNotify bool
	DebugAPDU  bool
	DebugHTTP  bool
	// HideIdentifiers obscures EIDs and ICCIDs in the UI and the log.
	HideIdentifiers bool
	// Theme is the appearance: ThemeSystem, ThemeLight or ThemeDark.
	Theme string
}

// Themes (Config.Theme).
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// BaudRates are the AT baud rates to choose from.
var BaudRates = []int{9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600}

// Default returns the settings a launch starts with: PC/SC, no device
// chosen, the standard ISD-R AID, notifications sent automatically.
func Default() *Config {
	return &Config{
		AID:     DefaultAID,
		Backend: BackendPCSC,
		Backends: map[string]Backend{
			BackendPCSC: {},
			BackendCCID: {},
			BackendAT:   {Baud: DefaultATBaud, Timeout: DefaultATTimeout},
		},
		AutoNotify: true,
		Theme:      ThemeSystem,
	}
}
