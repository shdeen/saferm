package main

import (
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// newApplicationMenu returns the menu bar that the application shows on macOS.
// It holds the application menu, File with Close, the text commands of Edit,
// the zoom and full-screen commands of View, the Window menu, and Help with
// Learn More, which opens the documentation through the window service.
//
// The menu leaves out the commands that reload the window, which would
// discard what an open form holds, and Paste and Match Style, because every
// field holds plain text.
//
// The About item loses its role. macOS answers an item of that role with its
// own panel, which shows the bundle's version keys. Without the role, the
// item runs its handler, which shows the application's name and description:
// the version of the running build.
func newApplicationMenu(windowService *WindowService) *application.Menu {
	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)

	if aboutItem := menu.FindByRole(application.About); aboutItem != nil {
		aboutItem.SetRole(application.NoRole)
	}

	menu.AddRole(application.FileMenu)

	editMenu := menu.AddSubmenu(appstrings.Text("menu.edit"))
	editMenu.AddRole(application.Undo)
	editMenu.AddRole(application.Redo)
	editMenu.AddSeparator()
	editMenu.AddRole(application.Cut)
	editMenu.AddRole(application.Copy)
	editMenu.AddRole(application.Paste)
	editMenu.AddRole(application.Delete)
	editMenu.AddRole(application.SelectAll)
	editMenu.AddSeparator()
	editMenu.AddRole(application.SpeechMenu)

	viewMenu := menu.AddSubmenu(appstrings.Text("menu.view"))
	viewMenu.AddRole(application.ResetZoom)
	viewMenu.AddRole(application.ZoomIn)
	viewMenu.AddRole(application.ZoomOut)
	viewMenu.AddSeparator()
	viewMenu.AddRole(application.ToggleFullscreen)

	menu.AddRole(application.WindowMenu)

	helpMenu := menu.AddSubmenu(appstrings.Text("menu.help"))
	helpMenu.Add(appstrings.Text("menu.learnMore")).OnClick(windowService.learnMore)

	return menu
}
