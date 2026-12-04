package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"dirsync/src/localfs"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed ui/dist
var frontend embed.FS

//go:embed src/icons/icon.png
var icon []byte

const contentSecurityPolicy = "default-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'"

func main() {
	assets, err := fs.Sub(frontend, "ui/dist")
	if err != nil {
		log.Fatal(err)
	}

	folders := localfs.NewService(func(side string) (string, error) {
		return application.Get().Dialog.OpenFile().
			SetTitle("Choose " + side + " folder").
			CanChooseDirectories(true).
			CanChooseFiles(false).
			CanCreateDirectories(false).
			PromptForSingleSelection()
	})
	app := application.New(application.Options{
		Name:        "DirSync",
		Description: "Desktop utility for copying missing files between devices",
		Icon:        icon,
		Services:    []application.Service{application.NewService(folders)},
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

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "DirSync",
		Width:            980,
		Height:           680,
		MinWidth:         560,
		MinHeight:        440,
		URL:              "/",
		BackgroundColour: application.NewRGB(17, 19, 24),
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
