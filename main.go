// Command rowlark is the desktop app: a Go backend with a TypeScript UI drawn
// by the system's own web view.
package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"rowlark/app"
)

// The built frontend. Run `npm run build` in frontend/ first.
//
//go:embed all:frontend/dist
var assets embed.FS

// service is the saved connections, or made-up data when ROWLARK_SAMPLE is set:
// rows, queries and edits only work on that so far.
func service() *app.Service {
	if os.Getenv("ROWLARK_SAMPLE") != "" {
		return app.New()
	}
	path, err := app.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}
	return app.Load(path)
}

func main() {
	a := application.New(application.Options{
		Name:     "Rowlark",
		Services: []application.Service{application.NewService(service())},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		// Never leave Wails to pick: its debug log would include passwords.
		Logger: app.Logger(os.Stderr),
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	// Without an Edit menu, macOS gives the web view no ⌘C or ⌘V.
	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	a.Menu.Set(menu)
	a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Rowlark",
		Width:     1280,
		Height:    760,
		MinWidth:  760,
		MinHeight: 480,
		Mac:       application.MacWindow{Appearance: application.NSAppearanceNameDarkAqua},
		// The page's own background, so nothing flashes white while it loads.
		BackgroundColour: application.NewRGB(0x14, 0x16, 0x1b),
		URL:              "/",
	})
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}
