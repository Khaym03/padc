//go:build windows || server

// Command padc-desktop is the desktop app of padc. It also carries the CLI and keeps it installed.
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/Khaym03/padc/internal/clisetup"
	"github.com/Khaym03/padc/internal/desktop"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/version"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "--install-cli": // Run by the installer.
			exitOn(installCLI(clisetup.AddToPath))
		case "--uninstall-cli": // Run by the uninstaller.
			exitOn(clisetup.RemoveFromPath(appDir()))
		}
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return err
	}
	var window *application.WebviewWindow
	var started atomic.Bool
	var startOnce sync.Once

	// When an update is being installed, this process is the helper that replaces the executable:
	// New does that work and never returns, so nothing may run before it.
	app := application.New(application.Options{
		Name:        "padc",
		Description: "Power Automate Desktop companion for Classic Robin flows",
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(dist)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.khaym03.padc",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.Restore()
					window.Focus()
				}
			},
		},
	})

	ver := version.Get().Version
	var up desktop.Updater
	if desktop.IsReleaseVersion(ver) {
		source, err := desktop.ReleaseSource()
		if err != nil {
			return err
		}
		if err := app.Updater.Init(updater.Config{
			CurrentVersion: ver,
			Providers:      []updater.Provider{source},
			Window:         updater.WindowNone, // The title bar shows the progress instead.
		}); err != nil {
			return err
		}
		up = app.Updater
	}
	updates := desktop.NewUpdates(up, ver)
	app.Event.On(updater.EventDownloadProgress, func(e *application.CustomEvent) {
		if p, ok := e.Data.(updater.Progress); ok {
			updates.Progress(p.Written, p.Total)
		}
	})

	opts := desktop.Options{
		Service: service.DefaultOptions(),
		Emit:    func(name string, data any) { app.Event.Emit(name, data) },
		OnStart: func() {
			started.Store(true)
			startOnce.Do(func() {
				if window == nil {
					return
				}
				// Nudge the frameless window by 1px so WebView2 flushes its first paint.
				w, h := window.Size()
				if w > 0 && h > 0 {
					window.SetSize(w+1, h)
					window.SetSize(w, h)
				}
			})
		},
	}
	configurePlatform(&opts)
	api, err := desktop.New(opts, host{app}, updates)
	if err != nil {
		return err
	}
	app.RegisterService(application.NewService(api))

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "padc",
		Width:            1080,
		Height:           740,
		MinWidth:         440, // Narrow enough to sit beside PAD Designer.
		MinHeight:        480,
		Frameless:        true, // The app draws its own title bar.
		URL:              "/",
		BackgroundColour: application.NewRGB(24, 24, 27),
	})

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		for _, delay := range []time.Duration{2000 * time.Millisecond, 3000 * time.Millisecond} {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			if started.Load() {
				return
			}
			if window != nil {
				window.Reload()
			}
		}
	}()
	go desktop.Run(ctx, api)
	if len(embeddedCLI) > 0 {
		// After an update the CLI on disk is the previous one. PATH is left alone here: the
		// installer set it, and the user may have changed it on purpose.
		go func() {
			if err := installCLI(nil); err != nil {
				app.Logger.Warn("the CLI was not updated", "error", err)
			}
		}()
	}
	return app.Run()
}

func installCLI(addToPath func(string) error) error {
	dir := appDir()
	if err := clisetup.Write(dir, embeddedCLI); err != nil {
		return err
	}
	if addToPath == nil {
		return nil
	}
	return addToPath(dir)
}

func appDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// host gives the backend the few things it needs from the desktop.
type host struct{ app *application.App }

func (h host) PickFolder(title, start string) (string, error) {
	return h.app.Dialog.OpenFile().
		SetTitle(title).
		SetDirectory(start).
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true).
		PromptForSingleSelection()
}

func (h host) SaveFile(title, defaultName string) (string, error) {
	return h.app.Dialog.SaveFile().
		SetMessage(title).
		SetFilename(defaultName).
		AddFilter("Markdown (*.md)", "*.md").
		CanCreateDirectories(true).
		PromptForSingleSelection()
}

func (h host) OpenURL(url string) error     { return h.app.Browser.OpenURL(url) }
func (h host) OpenFolder(path string) error { return h.app.Browser.OpenFile(path) }
