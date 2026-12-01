package saferm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
	"github.com/shdeen/saferm/internal/review"
)

// defaultConfig returns the embedded default configuration, as decoded settings
// and as its TOML document.
func defaultConfig() (Result, error) {
	settings, err := config.Decode(config.DefaultDocument)

	return Result{Config: &settings, Document: config.DefaultDocument}, err
}

// configure returns the settings under the supplied home directory and reports
// malformed review rules. For setup, it installs and reloads the defaults,
// requesting confirmation before a reset replaces an existing file. Setup
// without reset returns a notice for an existing regular file and a read error
// for an unusable path.
func configure(ctx context.Context, request *Request, home string) (Result, error) {
	if !request.Setup {
		settings, err := config.Load(home)
		if err != nil {
			return Result{}, err
		}

		return Result{Config: &settings}, review.Validate(settings.RequireReview)
	}

	configPath := filepath.Join(home, config.Directory, config.Filename)

	exists, err := filesystem.Exists(configPath)
	if err != nil {
		return Result{}, err
	}

	if exists && !request.Reset {
		fileInfo, inspectErr := os.Stat(configPath)
		if inspectErr != nil {
			return Result{}, fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigRead, inspectErr)
		}

		if !fileInfo.Mode().IsRegular() {
			return Result{}, fmt.Errorf("%q: %w", configPath, errs.ErrConfigRead)
		}

		return Result{Notice: appstrings.Text("notice.configExists")}, nil
	}

	if exists && !request.Confirmed {
		return Result{Confirmation: &Confirmation{Prompt: appstrings.Text("prompt.configReset"), Path: configPath, DefaultYes: true}}, errs.ErrConfirmation
	}

	if err = config.Setup(ctx, home, request.Confirmed && request.Reset); err != nil {
		if errors.Is(err, os.ErrExist) {
			return Result{Notice: appstrings.Text("notice.configExists")}, nil
		}

		return Result{}, err
	}

	settings, err := config.Load(home)
	if err != nil {
		return Result{}, fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigRead, err)
	}

	return Result{Config: &settings, Notice: appstrings.Text("notice.configSaved")}, nil
}
