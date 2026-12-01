// Package config loads, decodes, installs, and updates the SafeRM configuration.
package config

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/filesystem"
)

// DefaultDocument is the embedded default configuration, in TOML.
//
//go:embed default.toml
var DefaultDocument string

// Names of the files and directory used for settings and history.
//   - Directory: the SafeRM directory under the user’s home directory.
//   - Filename: the configuration file in the SafeRM directory.
//   - Database: the action history database in the SafeRM directory.
const (
	Directory = ".saferm"
	Filename  = "config.toml"
	Database  = "saferm.sqlite"
)

// Settings holds the decoded SafeRM configuration. A nil configurable field
// represents an omitted setting. JSON and TypeScript lowercase the first letter
// of the listed Go names and spell the notification fields cliNoNotify and
// invalidCliNoNotify.
//   - TrashPath: the directory for recoverably deleted items.
//   - RetainPeriod: the retention period for resolved actions, in days.
//   - ListLimit: the maximum number of actions in a CLI text list, or zero for all actions.
//   - CLINoNotify: whether to suppress notifications for pending actions requested through the CLI.
//   - RequireReview: the patterns that require approval for a delete or move.
//   - Path: the configuration file path set by Load or Update, or empty when decoding a document directly.
//   - External: true for settings loaded from or saved to the configuration file.
//   - InvalidTrashPath: the rejected trash path as diagnostic text, or empty.
//   - InvalidRetainPeriod: the rejected retention period as diagnostic text, or empty.
//   - InvalidListLimit: the rejected list limit as diagnostic text, or empty.
//   - InvalidCLINoNotify: the rejected notification setting as diagnostic text, or empty.
type Settings struct {
	TrashPath           *string  `json:"trashPath"                     toml:"trash-path"`
	RetainPeriod        *int     `json:"retainPeriod"                  toml:"retain-period"`
	ListLimit           *int     `json:"listLimit"                     toml:"list-limit"`
	CLINoNotify         *bool    `json:"cliNoNotify"                   toml:"cli-no-notify"`
	RequireReview       []string `json:"requireReview"                 toml:"require-review"`
	Path                string   `json:"path"                          toml:"-"`
	External            bool     `json:"external"                      toml:"-"`
	InvalidTrashPath    string   `json:"invalidTrashPath,omitempty"    toml:"-"`
	InvalidRetainPeriod string   `json:"invalidRetainPeriod,omitempty" toml:"-"`
	InvalidListLimit    string   `json:"invalidListLimit,omitempty"    toml:"-"`
	InvalidCLINoNotify  string   `json:"invalidCliNoNotify,omitempty"  toml:"-"`
}

// fileSettings holds the values decoded from a configuration file before
// validation.
type fileSettings struct {
	// TrashPath holds the value of trash-path.
	TrashPath any `toml:"trash-path"`
	// RetainPeriod holds the value of retain-period.
	RetainPeriod any `toml:"retain-period"`
	// ListLimit holds the value of list-limit.
	ListLimit any `toml:"list-limit"`
	// CLINoNotify holds the value of cli-no-notify.
	CLINoNotify any `toml:"cli-no-notify"`
	// RequireReview holds the configured review patterns.
	RequireReview []string `toml:"require-review"`
}

// Home returns the current user's home directory, or ErrHomeRead when it cannot
// be determined.
func Home() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrHomeRead, err)
	}

	return home, nil
}

// Load reads the configuration under the supplied home directory and returns
// the settings, using the embedded defaults if the file is absent. It also uses
// a default for an omitted or unusable scalar setting and records rejected
// values in the corresponding Invalid fields. A blank trash path selects the
// default without a diagnostic.
func Load(home string) (Settings, error) {
	configPath := filepath.Join(home, Directory, Filename)
	document, err := os.ReadFile(configPath)
	external := true

	if errors.Is(err, os.ErrNotExist) {
		if _, linkErr := os.Lstat(configPath); !errors.Is(linkErr, os.ErrNotExist) {
			return Settings{}, fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigRead, err)
		}

		document, external, err = []byte(DefaultDocument), false, nil
	}

	if err != nil {
		return Settings{}, fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigRead, err)
	}

	settings, err := Decode(DefaultDocument)
	if err != nil {
		return Settings{}, err
	}

	settings.Path, settings.External = configPath, external
	if !external {
		return settings, nil
	}

	var file fileSettings
	if err := decodeDocument(string(document), &file); err != nil {
		return Settings{}, err
	}

	settings.RequireReview = file.RequireReview
	settings.TrashPath, settings.InvalidTrashPath = applicableTrashPath(file.TrashPath, home, settings.TrashPath)
	settings.RetainPeriod, settings.InvalidRetainPeriod = applicableCount(file.RetainPeriod, settings.RetainPeriod)
	settings.ListLimit, settings.InvalidListLimit = applicableCount(file.ListLimit, settings.ListLimit)
	settings.CLINoNotify, settings.InvalidCLINoNotify = applicableSwitch(file.CLINoNotify, settings.CLINoNotify)

	return settings, nil
}

// Decode parses a TOML configuration document. It returns ErrConfigDecode when
// the document is malformed.
func Decode(document string) (Settings, error) {
	var settings Settings
	if err := decodeDocument(document, &settings); err != nil {
		return Settings{}, err
	}

	return settings, nil
}

// decodeDocument decodes the TOML document into the supplied destination. It
// wraps ErrConfigDecode if parsing fails or a value cannot be stored in its
// destination field.
func decodeDocument(document string, target any) error {
	if _, err := toml.Decode(document, target); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrConfigDecode, err)
	}

	return nil
}

// applicableTrashPath returns the configured trash path if it can be used under
// the supplied home directory. Otherwise it returns the embedded path and a
// diagnostic value, which is empty for an omitted or blank path.
func applicableTrashPath(fileValue any, home string, embeddedPath *string) (applicablePath *string, invalidValue string) {
	if fileValue == nil {
		return embeddedPath, ""
	}

	trashPath, isString := fileValue.(string)
	if !isString {
		return embeddedPath, fmt.Sprint(fileValue)
	}

	if strings.TrimSpace(trashPath) == "" {
		return embeddedPath, ""
	}

	if !trashUsable(trashPath, home) {
		return embeddedPath, trashPath
	}

	return &trashPath, ""
}

// trashUsable reports whether the trash path resolves under the supplied home
// directory and names either a directory or a path that does not yet exist.
func trashUsable(trashPath, home string) bool {
	resolved, err := filesystem.Resolve(trashPath, home)
	if err != nil {
		return false
	}

	fileInfo, err := os.Stat(resolved)
	if err == nil {
		return fileInfo.IsDir()
	}

	return errors.Is(err, os.ErrNotExist)
}

// applicableCount returns the configured count if it is a nonnegative integer
// that fits in an int. Otherwise it returns the embedded count and a diagnostic
// value, which is empty for an omitted setting.
func applicableCount(fileValue any, embeddedCount *int) (applicableCount *int, invalidValue string) {
	if fileValue == nil {
		return embeddedCount, ""
	}

	fileCount, isInteger := fileValue.(int64)
	if !isInteger || fileCount < 0 || fileCount > math.MaxInt {
		return embeddedCount, writtenValue(fileValue)
	}

	count := int(fileCount)

	return &count, ""
}

// applicableSwitch returns the configured boolean, or the embedded choice if
// the value is absent or invalid. Its second result describes an invalid value
// and is empty otherwise.
func applicableSwitch(fileValue any, embeddedChoice *bool) (applicableChoice *bool, invalidValue string) {
	if fileValue == nil {
		return embeddedChoice, ""
	}

	fileChoice, isBoolean := fileValue.(bool)
	if !isBoolean {
		return embeddedChoice, writtenValue(fileValue)
	}

	return &fileChoice, ""
}

// writtenValue formats a rejected configuration value for display. It quotes
// empty and whitespace-only strings.
func writtenValue(fileValue any) string {
	if text, isString := fileValue.(string); isString && strings.TrimSpace(text) == "" {
		return strconv.Quote(text)
	}

	return fmt.Sprint(fileValue)
}

// Trash returns the absolute path of the trash directory, expanding a leading ~
// to the home directory. It returns ErrConfigMissing when trash-path is omitted
// and ErrConfigInvalid when it is blank.
func (settings *Settings) Trash(home string) (string, error) {
	if settings.TrashPath == nil {
		return "", fmt.Errorf("%q: %w", "trash-path", errs.ErrConfigMissing)
	}

	if strings.TrimSpace(*settings.TrashPath) == "" {
		return "", fmt.Errorf("%q: %w", "trash-path", errs.ErrConfigInvalid)
	}

	trashPath := filesystem.ExpandHome(*settings.TrashPath, home)

	resolved, err := filepath.Abs(trashPath)
	if err != nil {
		return "", fmt.Errorf("%q: %w: %w", trashPath, errs.ErrPathResolve, err)
	}

	return resolved, nil
}

// Retention returns the retention period in days. It returns ErrConfigMissing
// when retain-period is omitted and ErrConfigInvalid when it is negative.
func (settings *Settings) Retention() (int, error) {
	return requiredCount("retain-period", settings.RetainPeriod)
}

// Limit returns the maximum number of actions in a CLI text list, or zero for
// all actions. It returns ErrConfigMissing for an omitted limit and
// ErrConfigInvalid for a negative one.
func (settings *Settings) Limit() (int, error) {
	return requiredCount("list-limit", settings.ListLimit)
}

// requiredCount returns the count of the named setting. It returns
// ErrConfigMissing for a nil count and ErrConfigInvalid for a negative one.
func requiredCount(settingName string, count *int) (int, error) {
	if count == nil {
		return 0, fmt.Errorf("%q: %w", settingName, errs.ErrConfigMissing)
	}

	if *count < 0 {
		return 0, fmt.Errorf("%q: %w", settingName, errs.ErrConfigInvalid)
	}

	return *count, nil
}

// Setup writes DefaultDocument to the configuration file under the home
// directory, creating the SafeRM directory when it is absent. It replaces an
// existing file only when the caller has confirmed the replacement; otherwise
// it fails and leaves that file unchanged.
func Setup(ctx context.Context, home string, confirmed bool) error {
	configPath := filepath.Join(home, Directory, Filename)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOperationCanceled, err)
	}

	if err := os.MkdirAll(filepath.Dir(configPath), filesystem.PrivateDirectoryMode); err != nil {
		return fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigWrite, err)
	}

	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if confirmed {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}

	file, err := os.OpenFile(configPath, flags, filesystem.PrivateFileMode)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigWrite, err)
	}

	_, writeErr := file.WriteString(DefaultDocument)

	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return fmt.Errorf("%q: %w: %w", configPath, errs.ErrConfigWrite, err)
	}

	return nil
}
