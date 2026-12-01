package main

import (
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// newApplicationMenu returns the macOS menu bar with the application’s About handler
// and the window service’s Learn More command.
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
