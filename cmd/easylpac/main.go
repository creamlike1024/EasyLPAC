// Command easylpac is the EasyLPAC desktop app: an LPA for eUICC cards
// with libeuicc linked in, its interface drawn by MyGo.
package main

import (
	"log"
	"path/filepath"

	"github.com/egoist/mygo"

	"EasyLPAC/internal/app"
	"EasyLPAC/internal/settings"
)

// Version is set at build time (-ldflags "-X main.Version=...").
var Version = "development"

func main() {
	isDemo := demoBuild
	if v := mygo.App.Version(); v != "" {
		Version = v
	}
	// The settings are kept in the settings file, the language by MyGo
	// (SetLocale). A launch chooses no device: the remembered one is
	// chosen again once found (App.RefreshDevices). Demo builds keep
	// nothing, and leave the real settings alone.
	opts := app.Options{Version: Version, Settings: settings.Default()}
	var problems []error
	if isDemo {
		useDemo(&opts)
	} else {
		var store *settings.Store
		opts.Settings, store, problems = loadSettings()
		if store != nil {
			opts.Persist = store.Save
		}
	}
	mygo.Theme.SetSource(mygo.ThemeSource(opts.Settings.Theme))

	g := newGUI(mygo.Clipboard)
	g.demo = isDemo
	title := "EasyLPAC"
	if isDemo {
		title = "EasyLPAC (Demo)"
	}
	mygo.App.WhenReady(func() {
		g.locale = chosenLocale()
		g.openWindows(title)
		opts.Dispatch = g.update
		g.app = app.New(opts)
		if isDemo {
			g.app.Logger.Info("demo mode: simulated card and SM-DP+")
		}
		g.app.Log.OnAppend(g.invalidate)
		for _, err := range problems {
			g.app.Logger.Warn("settings", "problem", err)
		}
		// One look for devices at launch; after that only when asked.
		g.app.RefreshDevices()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// loadSettings reads the settings file in the app's data directory.
func loadSettings() (*settings.Config, *settings.Store, []error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		cfg := settings.Default()
		cfg.Backend = app.SupportedBackends[0]
		return cfg, nil, []error{err}
	}
	return settings.Load(filepath.Join(dir, settings.FileName), app.SupportedBackends)
}
