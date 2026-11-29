// Command saferm provides recoverable deletion and reversible moves.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/shdeen/saferm/cmd/saferm/output"
	"github.com/shdeen/saferm/internal/config"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/urfave/cli/v3"
)

// main runs the command line, canceling it on an interrupt signal, and exits
// with status 1 on failure.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	command := newCommand()
	err := execute(ctx, command, os.Args)

	stop()

	if err != nil {
		os.Exit(1)
	}
}

// newCommand builds the saferm root command with its operation, version, and
// help commands. A command line that names no command runs runDefault, and
// refuseVersionCommand runs before every command. It also
// replaces cli.ShowCommandHelp with showCommandHelp.
func newCommand() *cli.Command {
	command := &cli.Command{
		Name: "saferm", Action: runDefault, Before: refuseVersionCommand, ExitErrHandler: deferCommandExit,
		Flags: []cli.Flag{&cli.BoolFlag{Name: commandVersion, Aliases: []string{"v"}, Usage: helpText("flag.version"), Local: true}},
		Commands: []*cli.Command{
			{Name: saferm.Delete, Action: runCommand, Arguments: commandArguments(argumentSource, argumentReason), Flags: metadataFlags()},
			{Name: saferm.Move, Action: runCommand, Arguments: commandArguments(argumentSource, argumentDestination, argumentReason), Flags: metadataFlags()},
			{Name: saferm.List, Action: runCommand, Flags: []cli.Flag{
				stringFlag(flagType), stringFlag(flagStatus),
				&cli.IntFlag{Name: flagLimit, Usage: helpText("flag." + flagLimit), Local: true, HideDefault: true, Config: cli.IntegerConfig{Base: 10}},
			}},
			{Name: saferm.View, Action: runCommand, Arguments: commandArguments(argumentID)},
			{Name: saferm.Dispose, Action: runCommand, Arguments: commandArguments(argumentID, argumentDecision)},
			{Name: saferm.Restore, Action: runCommand, Arguments: commandArguments(argumentID)},
			{Name: saferm.Purge, Action: runCommand, Arguments: []cli.Argument{&cli.StringArgs{Name: argumentIDs, Max: -1}}},
			{Name: saferm.Cleanup, Action: runCommand, Flags: []cli.Flag{boolFlag(flagOrphans)}},
			{Name: saferm.Config, Action: runCommand, Flags: []cli.Flag{boolFlag(flagDefault), boolFlag(flagSetup), boolFlag(flagReset)}},
			{Name: commandVersion, Action: showVersion},
			{Name: commandHelp, Action: showHelp, Arguments: []cli.Argument{&cli.StringArgs{Name: argumentTopic, Max: -1}}},
		},
	}
	for _, operation := range command.Commands {
		if operation.Name == saferm.Move || operation.Name == saferm.Restore {
			operation.Flags = append(operation.Flags, &cli.BoolFlag{Name: flagForce, Aliases: []string{"f"}, Usage: helpText("flag.force"), Local: true})
		}

		if operation.Name != commandHelp {
			operation.Flags = append(operation.Flags, &cli.BoolFlag{Name: flagJSON, Aliases: []string{"j"}, Usage: helpText("flag.json"), Local: true})
		}
	}

	// urfave/cli exposes this callback for application-specific help routing.
	cli.ShowCommandHelp = showCommandHelp

	configureHelp(command)

	return command
}

// commandArguments declares one positional string argument for each name, in
// the order given.
func commandArguments(names ...string) []cli.Argument {
	declaredArguments := make([]cli.Argument, 0, len(names))
	for _, name := range names {
		declaredArguments = append(declaredArguments, &cli.StringArg{Name: name})
	}

	return declaredArguments
}

// metadataFlags declares the --requester and --description flags that delete
// and move share.
func metadataFlags() []cli.Flag {
	return []cli.Flag{stringFlag(flagRequester), stringFlag(flagDescription)}
}

// stringFlag declares a string flag that applies only to its own command. The
// flag's usage is the help copy for its name.
func stringFlag(name string) *cli.StringFlag {
	return &cli.StringFlag{Name: name, Usage: helpText("flag." + name), Local: true}
}

// boolFlag declares a boolean flag that applies only to its own command. The
// flag's usage is the help copy for its name.
func boolFlag(name string) *cli.BoolFlag {
	return &cli.BoolFlag{Name: name, Usage: helpText("flag." + name), Local: true}
}

// refuseVersionCommand returns ErrInputInvalid, before any command runs, for a
// command line that gives the root's version switch together with a command.
func refuseVersionCommand(ctx context.Context, command *cli.Command) (context.Context, error) {
	if command.Bool(commandVersion) && command.Command(command.Args().First()) != nil {
		return ctx, fmt.Errorf("--%s %q: %w", commandVersion, command.Args().First(), errs.ErrInputInvalid)
	}

	return ctx, nil
}

// runDefault handles a command line that names no command. It returns
// ErrCommandUnknown for a first argument that is no command, writes the
// version for --version, and otherwise writes the root help page.
func runDefault(ctx context.Context, command *cli.Command) error {
	if command.Args().Present() {
		return fmt.Errorf("%q: %w", command.Args().First(), errs.ErrCommandUnknown)
	}

	if command.Bool(commandVersion) {
		return showVersion(ctx, command)
	}

	return showHelp(ctx, command)
}

// readLimit returns the most actions that a list writes, where zero is no
// limit: the --limit that the command line gives, which must be 0 or more or
// readLimit returns ErrInputInvalid; without one, the configured list-limit
// for a text list, and no limit for a JSON list.
func readLimit(command *cli.Command, asJSON bool) (int, error) {
	if command.IsSet(flagLimit) {
		limit := command.Int(flagLimit)
		if limit < 0 {
			return 0, fmt.Errorf("--%s %d: %w", flagLimit, limit, errs.ErrInputInvalid)
		}

		return limit, nil
	}

	if asJSON {
		return 0, nil
	}

	home, err := config.Home()
	if err != nil {
		return 0, err
	}

	settings, err := config.Load(home)
	if err != nil {
		return 0, err
	}

	return settings.Limit()
}

// runCommand translates a parsed operation command into a saferm.Request and
// carries it out on the command's input, output, and error streams. The
// request comes from the command line. A list is written up to the limit that
// readLimit returns.
func runCommand(ctx context.Context, command *cli.Command) error {
	asJSON := command.Bool(flagJSON)
	request := saferm.Request{
		Command:        command.Name,
		Source:         command.StringArg(argumentSource),
		Destination:    command.StringArg(argumentDestination),
		Reason:         command.StringArg(argumentReason),
		ID:             command.StringArg(argumentID),
		IDs:            command.StringArgs(argumentIDs),
		Decision:       command.StringArg(argumentDecision),
		ExtraArguments: command.Args().Slice(),
		Requester:      command.String(flagRequester),
		Description:    command.String(flagDescription),
		Type:           command.String(flagType),
		Status:         command.String(flagStatus),
		Force:          command.Bool(flagForce),
		Orphans:        command.Bool(flagOrphans),
		Default:        command.Bool(flagDefault),
		Setup:          command.Bool(flagSetup),
		Reset:          command.Bool(flagReset),
		CLI:            true,
	}

	terminal := output.Terminal{Input: command.Reader, Output: command.Root().Writer, Errors: command.Root().ErrWriter, JSON: asJSON}

	if command.Name == saferm.List {
		limit, err := readLimit(command, asJSON)
		if err != nil {
			return err
		}

		return terminal.ListActions(ctx, &request, limit)
	}

	return terminal.Execute(ctx, &request)
}

// execute runs the command line. On failure, it writes the error to the
// command's error stream, as JSON when the operation was given --json, and
// returns the error joined with any failure to write it. It writes nothing
// for ErrCommandUnfinished, whose cause the command's result already states.
func execute(ctx context.Context, command *cli.Command, commandLineArguments []string) error {
	if err := command.Run(ctx, commandLineArguments); err != nil {
		if errors.Is(err, errs.ErrCommandUnfinished) {
			return errs.ErrCommandUnfinished
		}

		terminal := output.Terminal{Errors: command.ErrWriter}
		if operation := command.Command(command.Args().First()); operation != nil {
			terminal.JSON = operation.Bool(flagJSON)
		}

		return errors.Join(err, terminal.Failure(err))
	}

	return nil
}

// commandUsageError wraps an error from parsing flags with the command's full
// name and ErrInputInvalid.
func commandUsageError(_ context.Context, command *cli.Command, err error, _ bool) error {
	return fmt.Errorf("%q: %w: %w", command.FullName(), errs.ErrInputInvalid, err)
}

// deferCommandExit handles a command error by doing nothing, which leaves
// reporting the error to execute and exiting to main.
func deferCommandExit(context.Context, *cli.Command, error) {}

// Names of the help and version commands, the flags, and the positional
// arguments. The version command's name is also the name of the root's
// version flag.
const (
	commandHelp         = "help"
	commandVersion      = "version"
	flagJSON            = "json"
	flagRequester       = "requester"
	flagDescription     = "description"
	flagType            = "type"
	flagStatus          = "status"
	flagLimit           = "limit"
	flagForce           = "force"
	flagOrphans         = "orphans"
	flagDefault         = "default"
	flagSetup           = "setup"
	flagReset           = "reset"
	argumentSource      = "source"
	argumentReason      = "reason"
	argumentDestination = "destination"
	argumentID          = "id"
	argumentIDs         = "ids"
	argumentDecision    = "decision"
	argumentTopic       = "topic"
)
