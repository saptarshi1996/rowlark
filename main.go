// Command rowlark is the desktop app. The UI currently runs on sample data.
package main

import (
	"fyne.io/fyne/v2/app"

	"rowlark/ui"
)

func main() {
	ui.New(app.NewWithID("dev.rowlark.app")).Run()
}
