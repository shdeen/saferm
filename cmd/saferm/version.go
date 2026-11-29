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

// showVersion writes the version of this build, as release.Version returns
// it, to the command's output. A build that carries no module version shows
// the unset marker. It reads no settings and opens no history. The version
// command writes JSON when it was given --json, and returns ErrInputInvalid
// for a surplus argument.
func showVersion(_ context.Context, command *cli.Command) error {
	if command.Args().Present() {
		return fmt.Errorf("%q: %w", command.Args().Slice(), errs.ErrInputInvalid)
	}

	version := release.Version()
	if version == "" {
		version = appstrings.Text("display.unset")
	}

	terminal := output.Terminal{Output: command.Root().Writer, JSON: command.Bool(flagJSON)}

	return terminal.Version(version)
}
