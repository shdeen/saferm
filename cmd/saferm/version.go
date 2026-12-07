package main

import (
	"context"
	"fmt"

	"github.com/shdeen/saferm/cmd/saferm/output"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/release"
	"github.com/urfave/cli/v3"
)

// showVersion writes the build version, or the marker for an unset version, in the
// command’s output format. The text format puts the root command’s name before the
// version. It returns ErrInputInvalid for surplus arguments.
func showVersion(_ context.Context, command *cli.Command) error {
	if command.Args().Present() {
		return fmt.Errorf("%q: %w", command.Args().Slice(), errs.ErrInputInvalid)
	}

	version := release.Version()
	if version == "" {
		version = appstrings.Text("display.unset")
	}

	terminal := output.Terminal{Output: command.Root().Writer, JSON: command.Bool(flagJSON)}

	return terminal.Version(command.Root().Name, version)
}
