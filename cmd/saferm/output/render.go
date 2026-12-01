package output

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"github.com/shdeen/saferm/internal/appstrings"
	"github.com/shdeen/saferm/internal/errs"
	"github.com/shdeen/saferm/internal/saferm"
	"github.com/shdeen/saferm/internal/store"
)

// resultTemplate holds the templates for plain-text results.
//
//go:embed result.tmpl
var resultTemplate string

// render writes the command result to the supplied writer as text or JSON and returns
// any rendering or write error.
func render(writer io.Writer, asJSON bool, command string, result *saferm.Result) error {
	if asJSON {
		return renderJSON(writer, command, result)
	}

	if result.Notice != "" {
		return renderTemplate(writer, "notice", result.Notice)
	}

	if result.Document != "" {
		if _, err := io.WriteString(writer, result.Document); err != nil {
			return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
		}

		return nil
	}

	if result.Config != nil {
		return renderTemplate(writer, "config", result.Config)
	}

	if command == saferm.Cleanup {
		return renderTemplate(writer, "cleanup", result)
	}

	if command == saferm.List {
		return renderList(writer, result)
	}

	if command == saferm.View {
		return renderTemplate(writer, command, result)
	}

	return renderTemplate(writer, "summary", result)
}

// renderJSON writes settings directly when there is no accompanying notice, an action
// array for list, or a single action for view when exactly one is present. Otherwise it
// writes the full result. Recorded failures contain their literal quoted values.
func renderJSON(writer io.Writer, command string, result *saferm.Result) error {
	if result.Config != nil && result.Notice == "" {
		return writeJSON(writer, result.Config)
	}

	printedResult := *result
	printedResult.Actions = literalActions(result.Actions)

	if command == saferm.List {
		return writeJSON(writer, printedResult.Actions)
	}

	if command == saferm.View && len(printedResult.Actions) == 1 {
		return writeJSON(writer, printedResult.Actions[0])
	}

	return writeJSON(writer, printedResult)
}

// literalActions returns a copy of the actions with quoted values unescaped in failure
// messages. It returns nil for a nil slice.
func literalActions(actions []store.Action) []store.Action {
	if actions == nil {
		return nil
	}

	literal := make([]store.Action, len(actions))
	for actionIndex := range actions {
		literal[actionIndex] = actions[actionIndex]
		literal[actionIndex].Failure = errs.Unescape(actions[actionIndex].Failure)
	}

	return literal
}

// writeJSON writes the value to the writer as indented JSON.
func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	return nil
}

// renderTemplate executes the named result template with the data and writes
// the complete output to the writer. It writes nothing when the template fails.
func renderTemplate(writer io.Writer, name string, data any) error {
	invalidValues := invalidValueFormatter{colored: isTerminal(writer)}
	functions := template.FuncMap{
		"appstring": appstrings.Text, "date": displayDate, "status": displayStatus, "operation": displayOperation, "value": displayValue,
		"configField": formatConfigurationField, "invalidValue": invalidValues.format,
		"paths": formatListPaths, "words": shortenWords, "literal": errs.Unescape,
	}

	parsed, err := template.New("result").Funcs(functions).Parse(resultTemplate)
	if err != nil {
		return fmt.Errorf("%q: %w: %w", name, errs.ErrTemplateRender, err)
	}

	var buffer bytes.Buffer
	if err = parsed.ExecuteTemplate(&buffer, name, data); err != nil {
		return fmt.Errorf("%q: %w: %w", name, errs.ErrTemplateRender, err)
	}

	if _, err = buffer.WriteTo(writer); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	return nil
}

// RenderString executes a template document with the data and returns the
// output.
func RenderString(document string, data any) (string, error) {
	parsed, err := template.New("prompt").Parse(document)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrTemplateRender, err)
	}

	var buffer bytes.Buffer
	if err = parsed.Execute(&buffer, data); err != nil {
		return "", fmt.Errorf("%w: %w", errs.ErrTemplateRender, err)
	}

	return buffer.String(), nil
}

// displayDate formats the timestamp in local time using the layout named by the
// catalog key. It returns the unset marker for a zero timestamp.
func displayDate(layoutKey string, timestamp time.Time) string {
	if timestamp.IsZero() {
		return appstrings.Text("display.unset")
	}

	return timestamp.Local().Format(appstrings.Text(layoutKey))
}

// renderList writes the action list as aligned text columns. If the template fails, it
// returns the error before writing to the supplied writer.
func renderList(writer io.Writer, result *saferm.Result) error {
	var cells bytes.Buffer
	if err := renderTemplate(&cells, saferm.List, result); err != nil {
		return err
	}

	if _, err := io.WriteString(writer, alignColumns(cells.String())); err != nil {
		return fmt.Errorf("%w: %w", errs.ErrOutputWrite, err)
	}

	return nil
}

// alignColumns returns a table from tab-separated text. It pads each column except the
// last to the widest cell plus the column gap, using terminal display widths.
func alignColumns(text string) string {
	listLines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	lineCells, columnCount := make([][]string, 0, len(listLines)), 0

	for _, listLine := range listLines {
		cells := strings.Split(listLine, "\t")
		lineCells, columnCount = append(lineCells, cells), max(columnCount, len(cells)-1)
	}

	columnWidths := make([]int, columnCount)

	for _, cells := range lineCells {
		for cellIndex, cell := range cells[:len(cells)-1] {
			columnWidths[cellIndex] = max(columnWidths[cellIndex], runewidth.StringWidth(cell))
		}
	}

	var aligned strings.Builder

	for _, cells := range lineCells {
		for cellIndex, cell := range cells[:len(cells)-1] {
			aligned.WriteString(runewidth.FillRight(cell, columnWidths[cellIndex]+listColumnGap))
		}

		aligned.WriteString(cells[len(cells)-1])
		aligned.WriteByte('\n')
	}

	return aligned.String()
}

// formatListPaths returns the source of a deletion or both paths of a move separated by
// an arrow. It escapes control characters and shortens the paths to fit the list
// column.
func formatListPaths(action *store.Action) string {
	if action.Type != saferm.Move {
		return shortenPath(escapeControls(action.Source), listPathsWidth)
	}

	arrow := " " + appstrings.Text("list.to") + " "
	source, destination := shortenMove(escapeControls(action.Source), escapeControls(action.Destination), listPathsWidth-runewidth.StringWidth(arrow))

	return source + arrow + destination
}

// escapeControls returns the text with each control character represented by its
// backslash escape.
func escapeControls(text string) string {
	var escaped strings.Builder

	for _, character := range text {
		if unicode.IsControl(character) {
			quoted := strconv.QuoteRune(character)
			escaped.WriteString(quoted[1 : len(quoted)-1])
		} else {
			escaped.WriteRune(character)
		}
	}

	return escaped.String()
}

// shortenPath returns the widest available path form that fits the given display width.
// If even the filename is too wide, it replaces the middle of the name with an
// ellipsis.
func shortenPath(path string, width int) string {
	forms := pathForms(path)
	for _, form := range forms {
		if runewidth.StringWidth(form) <= width {
			return form
		}
	}

	return cutMiddle(forms[len(forms)-1], width)
}

// shortenMove returns the source and destination shortened to share the available
// display width. It removes directories from the wider path first, preserving both
// filenames until the names alone exceed the available width.
func shortenMove(source, destination string, width int) (shownSource, shownDestination string) {
	sourceForms, destinationForms := pathForms(source), pathForms(destination)

	for {
		sourceWidth, destinationWidth := runewidth.StringWidth(sourceForms[0]), runewidth.StringWidth(destinationForms[0])
		if sourceWidth+destinationWidth <= width {
			return sourceForms[0], destinationForms[0]
		}

		widerForms, otherForms := &destinationForms, &sourceForms
		if sourceWidth > destinationWidth {
			widerForms, otherForms = &sourceForms, &destinationForms
		}

		switch {
		case len(*widerForms) > 1:
			*widerForms = (*widerForms)[1:]
		case len(*otherForms) > 1:
			*otherForms = (*otherForms)[1:]
		default:
			shownSource = cutMiddle(sourceForms[0], max(width/2, width-destinationWidth))

			return shownSource, cutMiddle(destinationForms[0], width-runewidth.StringWidth(shownSource))
		}
	}
}

// pathForms returns progressively narrower versions of a path, starting with the full
// path and ending with the filename. Intermediate versions replace directories with an
// ellipsis.
func pathForms(path string) []string {
	separator, ellipsis := string(filepath.Separator), appstrings.Text(ellipsisKey)

	root := filepath.VolumeName(path)
	if strings.HasPrefix(path[len(root):], separator) {
		root += separator
	}

	names := strings.Split(path[len(root):], separator)
	narrowedForms := make([]string, 0, len(names)+2)

	for keptCount := len(names) - 2; keptCount >= 2; keptCount-- {
		narrowedForms = append(narrowedForms, root+names[0]+separator+ellipsis+separator+strings.Join(names[len(names)-keptCount:], separator))
	}

	if len(names) > 1 {
		narrowedForms = append(narrowedForms, ellipsis+separator+strings.Join(names[len(names)-2:], separator))
	}

	if len(names) > 2 {
		narrowedForms = append(narrowedForms, root+names[0]+separator+ellipsis+separator+names[len(names)-1])
	}

	narrowedForms = append(narrowedForms, ellipsis+separator+names[len(names)-1], names[len(names)-1])
	forms := append(make([]string, 0, len(narrowedForms)+1), path)

	for _, narrowedForm := range narrowedForms {
		if runewidth.StringWidth(narrowedForm) < runewidth.StringWidth(forms[len(forms)-1]) {
			forms = append(forms, narrowedForm)
		}
	}

	return forms
}

// cutMiddle returns text unchanged if it fits the display width. Otherwise it replaces
// the middle with an ellipsis and gives each end an equal column budget. The ellipsis
// remains even if it exceeds the available width.
func cutMiddle(text string, width int) string {
	textWidth := runewidth.StringWidth(text)
	if textWidth <= width {
		return text
	}

	ellipsis := appstrings.Text(ellipsisKey)
	keptWidth := max(width-runewidth.StringWidth(ellipsis), 0) / 2

	ending := text
	for runewidth.StringWidth(ending) > keptWidth {
		_, characterSize := utf8.DecodeRuneInString(ending)
		ending = ending[characterSize:]
	}

	return runewidth.Truncate(text, keptWidth, "") + ellipsis + ending
}

// shortenWords returns a single line for a reason or requester. It collapses
// whitespace, substitutes the unset marker for an empty string, and truncates long text
// to the column width with an ellipsis.
func shortenWords(words string) string {
	return runewidth.Truncate(strings.Join(strings.Fields(displayValue(words)), " "), listWordsWidth, appstrings.Text(ellipsisKey))
}

// displayStatus returns the name of a status code.
func displayStatus(status int) string { return appstrings.Text("status." + strconv.Itoa(status)) }

// displayOperation returns the display name of an action type.
func displayOperation(operation string) string { return appstrings.Text("operation." + operation) }

// displayValue formats strings, string lists, and settings supplied as pointers to
// strings, integers, or booleans. It returns the unset marker for an unsupported value,
// a nil pointer or slice, or an empty plain string.
func displayValue(value any) string {
	switch setting := value.(type) {
	case *string:
		if setting != nil {
			return *setting
		}
	case *int:
		if setting != nil {
			return strconv.Itoa(*setting)
		}
	case *bool:
		if setting != nil {
			return strconv.FormatBool(*setting)
		}
	case []string:
		if setting != nil {
			return "[" + strings.Join(setting, ", ") + "]"
		}
	case string:
		if setting != "" {
			return setting
		}
	}

	return appstrings.Text("display.unset")
}

// ellipsisKey identifies the mark used for omitted text in the action list.
const ellipsisKey = "list.ellipsis"

// Layout of a text list, in terminal columns.
//   - listColumnGap: the space between two columns
//   - listPathsWidth: the room for the paths of one action
//   - listWordsWidth: the room for a reason, and for a requester
const (
	listColumnGap  = 2
	listPathsWidth = 80
	listWordsWidth = 40
)
