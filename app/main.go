// Command app is the Listwright desktop window (Wails). The same internal/
// packages back the command-line tool in cmd/listwright.
package main

import (
	"context"
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/zanidnik-lgtm/listwright/app/ui"
)

//go:embed all:frontend
var assets embed.FS

func main() {
	app := ui.New()
	var ctx context.Context
	app.PickDir = func() (string, error) {
		return wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{Title: "Choose the player's drive or a folder with music"})
	}
	app.PickLibraryDir = func() (string, error) {
		return wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{Title: "Choose a folder with your music on this computer"})
	}
	app.OpenURL = func(url string) { wr.BrowserOpenURL(ctx, url) }
	app.PickBackupDir = func() (string, error) {
		return wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{Title: "Choose a folder on this computer for the backup"})
	}
	app.Emit = func(event string, data ...any) {
		if ctx != nil {
			wr.EventsEmit(ctx, event, data...)
		}
	}
	err := wails.Run(&options.App{
		Title:       "Listwright",
		Width:       1180,
		Height:      780,
		MinWidth:    980,
		MinHeight:   640,
		AssetServer: &assetserver.Options{Assets: assets, Handler: app.Media()}, // /media/<id>: preview audio
		OnStartup:   func(c context.Context) { ctx = c; app.Startup(c) },
		Bind:        []interface{}{app},
		Windows:     &windows.Options{Theme: windows.SystemDefault},
	})
	if err != nil {
		log.Fatal(err)
	}
}
