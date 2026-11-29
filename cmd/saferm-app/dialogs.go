package main

import (
	"fmt"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// FileDialogs lets the frontend prompt for paths with native dialogs.
type FileDialogs struct{}

// ChooseDirectory prompts for an existing directory and returns the selected path, or
// an empty path on cancellation. The dialog opens in the supplied directory when
// that directory exists.
func (*FileDialogs) ChooseDirectory(currentPath string) (string, error) {
	homeDirectory, err := config.Home()
	if err != nil {
		return "", err
	}

	dialog := application.Get().Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
		ShowHiddenFiles(true).SetButtonText(appstrings.Text("dialog.select"))

	directoryExists, err := config.DirectoryExists(homeDirectory, currentPath)
	if err != nil {
		return "", err
	}

	if directoryExists {
		dialog.SetDirectory(filesystem.ExpandHome(currentPath, homeDirectory))
	}

	selectedPath, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrPathResolve, err)
	}

	return selectedPath, nil
}

// ChooseFile prompts for an existing file and returns the selected path, or an empty
// path on cancellation. The dialog shows hidden files and offers no
// directories for selection.
func (*FileDialogs) ChooseFile() (string, error) {
	selectedPath, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).ShowHiddenFiles(true).PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrPathResolve, err)
	}

	return selectedPath, nil
}
