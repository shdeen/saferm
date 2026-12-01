package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/BurntSushi/toml"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
)

// DirectoryExists reports whether the path names an existing directory,
// expanding a leading ~ to the home directory. It reports false for a blank
// path, a missing path, and a path to a file.
func DirectoryExists(home, directoryPath string) (bool, error) {
	if strings.TrimSpace(directoryPath) == "" {
		return false, nil
	}

	fileInfo, err := os.Stat(filesystem.ExpandHome(directoryPath, home))
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("%q: %w: %w", directoryPath, errs.ErrFileInspect, err)
	}

	return fileInfo.IsDir(), nil
}

// Update returns the settings under the supplied home directory after applying
// the requested changes. If any configurable field is non-nil, it writes all
// resulting settings to disk, including defaults used for rejected values. An
// empty review pattern list clears the rules.
func Update(ctx context.Context, home string, changes *Settings) (Settings, error) {
	settings, err := Load(home)
	if err != nil {
		return Settings{}, err
	}

	if changes.TrashPath == nil && changes.RetainPeriod == nil && changes.ListLimit == nil && changes.CLINoNotify == nil && changes.RequireReview == nil {
		return settings, nil
	}

	if err := applySettingsChanges(home, &settings, changes); err != nil {
		return Settings{}, err
	}

	var document bytes.Buffer
	if err = toml.NewEncoder(&document).Encode(settings); err != nil {
		return Settings{}, fmt.Errorf("%q: %w: %w", settings.Path, errs.ErrConfigWrite, err)
	}

	if err = ctx.Err(); err != nil {
		return Settings{}, fmt.Errorf("%w: %w", errs.ErrOperationCanceled, err)
	}

	if err = os.MkdirAll(filepath.Dir(settings.Path), filesystem.PrivateDirectoryMode); err != nil {
		return Settings{}, fmt.Errorf("%q: %w: %w", settings.Path, errs.ErrConfigWrite, err)
	}

	if err = os.WriteFile(settings.Path, document.Bytes(), filesystem.PrivateFileMode); err != nil {
		return Settings{}, fmt.Errorf("%q: %w: %w", settings.Path, errs.ErrConfigWrite, err)
	}

	settings.External = true
	settings.InvalidTrashPath, settings.InvalidRetainPeriod, settings.InvalidListLimit, settings.InvalidCLINoNotify = "", "", "", ""

	return settings, nil
}

// applySettingsChanges validates each supplied change and updates the
// corresponding field in the destination settings. Changes applied before a
// validation failure remain in the destination.
func applySettingsChanges(home string, settings, changes *Settings) error {
	if changes.TrashPath != nil {
		directoryExists, err := DirectoryExists(home, *changes.TrashPath)
		if err != nil {
			return err
		}

		if !directoryExists {
			return fmt.Errorf("%q: %w", *changes.TrashPath, errs.ErrConfigInvalid)
		}

		settings.TrashPath = changes.TrashPath
	}

	if changes.RetainPeriod != nil {
		if _, err := changes.Retention(); err != nil {
			return err
		}

		settings.RetainPeriod = changes.RetainPeriod
	}

	if changes.ListLimit != nil {
		if _, err := changes.Limit(); err != nil {
			return err
		}

		settings.ListLimit = changes.ListLimit
	}

	if changes.CLINoNotify != nil {
		settings.CLINoNotify = changes.CLINoNotify
	}

	if changes.RequireReview != nil {
		settings.RequireReview = changes.RequireReview
	}

	return nil
}
