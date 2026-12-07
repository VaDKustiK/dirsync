package main

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"dirsync/src/devices"
	"dirsync/src/localfs"
	"dirsync/src/pairs"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed ui/dist
var frontend embed.FS

//go:embed src/icons/icon.png
var icon []byte

//go:embed package.json
var packageMetadata []byte

const contentSecurityPolicy = "default-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'"

func main() {
	profile := flag.String("profile", "", "use a separate device profile for local testing")
	listen := flag.String("listen", "", "override the local TCP bind address")
	deviceName := flag.String("name", "", "override the displayed device name")
	noDiscovery := flag.Bool("no-discovery", false, "disable multicast discovery for this instance")
	showVersion := flag.Bool("version", false, "print the installed version and exit")
	flag.Parse()
	var metadata struct{ Version string }
	if err := json.Unmarshal(packageMetadata, &metadata); err != nil {
		log.Fatal(err)
	}
	if *showVersion {
		fmt.Println(metadata.Version)
		return
	}
	name := "DirSync"
	instanceID := "app.dirsync.desktop"
	var windows application.WindowsOptions
	var configDir string
	var err error
	if *profile == "" {
		configDir, err = os.UserConfigDir()
		if local := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && local != "" {
			configDir, err = local, nil
		}
		configDir = filepath.Join(configDir, "DirSync", "devices")
	} else {
		configDir, err = filepath.Abs(*profile)
		name += " (" + filepath.Base(configDir) + ")"
		windows.WebviewUserDataPath = filepath.Join(configDir, "webview")
		profileID := sha256.Sum256([]byte(configDir))
		instanceID += fmt.Sprintf(".profile-%x", profileID[:8])
	}
	if err != nil {
		log.Fatal(err)
	}
	deviceService := devices.NewService(devices.Config{
		Dir: configDir, Name: *deviceName, Version: metadata.Version,
		Listen: *listen, NoDiscovery: *noDiscovery,
	})
	assets, err := fs.Sub(frontend, "ui/dist")
	if err != nil {
		log.Fatal(err)
	}

	pickFolder := func(title string) (string, error) {
		return application.Get().Dialog.OpenFile().
			SetTitle(title).
			CanChooseDirectories(true).
			CanChooseFiles(false).
			CanCreateDirectories(false).
			PromptForSingleSelection()
	}
	folders := localfs.NewService(func(side string) (string, error) {
		return pickFolder("Choose " + side + " folder")
	})
	pairService, err := pairs.NewService(configDir, deviceService, pickFolder)
	if err != nil {
		log.Fatal(err)
	}
	var window *application.WebviewWindow
	var confirmClose func(func()) bool
	app := application.New(application.Options{
		Name:        name,
		Description: "Desktop utility for copying missing files between devices",
		Icon:        icon,
		Services: []application.Service{
			application.NewService(folders),
			application.NewService(deviceService),
			application.NewService(pairService),
		},
		Windows: windows,
		ShouldQuit: func() bool {
			return confirmClose == nil || confirmClose(func() { application.Get().Quit() })
		},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: instanceID},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
					next.ServeHTTP(w, r)
				})
			},
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	if err := localfs.RecoverStaging(filepath.Join(configDir, "staging")); err != nil {
		log.Print("Transfer recovery: ", err)
	}

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            name,
		Width:            980,
		Height:           680,
		MinWidth:         560,
		MinHeight:        440,
		URL:              "/",
		BackgroundColour: application.NewRGB(20, 23, 22),
	})
	var quitting, asking atomic.Bool
	confirmClose = func(continueClose func()) bool {
		if quitting.Load() || !pairService.HasActiveTransfer() {
			return true
		}
		if asking.CompareAndSwap(false, true) {
			go func() {
				defer asking.Store(false)
				dialog := app.Dialog.Question().SetTitle("Close DirSync?")
				if runtime.GOOS != "darwin" {
					dialog.AttachToWindow(window)
				}
				dialog.Message = "A sync is active. Closing DirSync stops the transfer. Completed files stay in the destination."
				dialog.AddButton("No").SetAsDefault().SetAsCancel()
				dialog.AddButton("Yes").OnClick(func() {
					quitting.Store(true)
					go continueClose()
				})
				dialog.Show()
			}()
		}
		return false
	}
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !confirmClose(func() { window.Close() }) {
			event.Cancel()
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
