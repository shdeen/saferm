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

// render writes an operation's result to the writer, either as JSON or through
// the plain-text template that fits the command and the contents of the result.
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

// renderJSON writes the result as JSON:
//   - the settings, for a result that has settings and no notice
//   - the list of actions, for the list command
//   - the action, for the view command
//
// For every other command it writes the whole result. A delete, move, dispose,
// restore, or purge result holds its actions in a list, also when it holds one
// action, with any problems beside them. Every action is written as
// literalActions returns it.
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

// literalActions returns a copy of the actions in which each recorded failure
// shows the paths that it quotes with their own characters. The actions
// themselves are not changed, and a nil list stays nil.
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

// displayDate formats a timestamp in local time, in the layout that the
// catalog holds under the key, or returns the unset marker for the zero time.
func displayDate(layoutKey string, timestamp time.Time) string {
	if timestamp.IsZero() {
		return appstrings.Text("display.unset")
	}

	return timestamp.Local().Format(appstrings.Text(layoutKey))
}

// renderList writes the text list of the result's actions. The "list"
// template gives each line its cells with a tab after every cell but the
// last, and renderList sets the cells of all lines in columns. It writes
// nothing when the template fails.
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

// alignColumns returns the lines of the text with their cells set in columns.
// A tab ends every cell of a line but the last. Each column is as wide, in
// terminal columns, as its widest cell, with the column gap after it, so a
// wide character counts as two. The last cell of a line is left as it is.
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

// formatListPaths returns the paths of a listed action, in the room that the
// list gives them: the source of a delete, and the source of a move, an
// arrow, and its destination. A delete's source is shortened as shortenPath
// describes, and the two paths of a move as shortenMove describes. A control
// character in a path is shown as escapeControls gives it.
func formatListPaths(action *store.Action) string {
	if action.Type != saferm.Move {
		return shortenPath(escapeControls(action.Source), listPathsWidth)
	}

	arrow := " " + appstrings.Text("list.to") + " "
	source, destination := shortenMove(escapeControls(action.Source), escapeControls(action.Destination), listPathsWidth-runewidth.StringWidth(arrow))

	return source + arrow + destination
}

// escapeControls returns the text with each control character, such as a line
// break or a tab, as its backslash escape, so that the text stays on one line
// and takes the room that it appears to take.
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

// shortenPath returns the widest form of the path, among those that pathForms
// gives, that is no wider than the width. When even the name alone is wider,
// it returns the name with its middle cut out.
func shortenPath(path string, width int) string {
	forms := pathForms(path)
	for _, form := range forms {
		if runewidth.StringWidth(form) <= width {
			return form
		}
	}

	return cutMiddle(forms[len(forms)-1], width)
}

// shortenMove returns a form of the source and a form of the destination of a
// move that together are no wider than the width. While the two are wider,
// the wider one gives way to its next narrower form, and the destination does
// when both are equally wide. Once one of them is down to its name, the other
// keeps giving way, so no name is cut while the two names fit the width. When
// the two names alone are still wider, their middles are cut out: a name that
// takes no more than half the width stays whole, and the other gets the rest.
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

// pathForms returns the forms in which the list can show a path, each
// narrower than the one before. The first is the whole path. The next leave
// folders out of the middle, with an ellipsis in their place: the leading
// folder with ever fewer of the last folders, down to the parent alone; then
// the parent without the leading folder; then the leading folder without the
// parent; then the name without any folder. The last form is the name alone.
// A form that would be no narrower than the one before it is left out.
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

// cutMiddle returns the text whole when it is no wider than the width. Wider
// text keeps its beginning and its end, in equal parts, around an ellipsis,
// so that it fits the width.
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

// shortenWords returns the words on one line, with each run of whitespace as
// one space. Words wider than listWordsWidth are cut so that, with the
// ellipsis that ends them, they take exactly that width. Empty words show
// the unset marker.
func shortenWords(words string) string {
	return runewidth.Truncate(strings.Join(strings.Fields(displayValue(words)), " "), listWordsWidth, appstrings.Text(ellipsisKey))
}

// displayStatus returns the name of a status code.
func displayStatus(status int) string { return appstrings.Text("status." + strconv.Itoa(status)) }

// displayOperation returns the display name of an action type.
func displayOperation(operation string) string { return appstrings.Text("operation." + operation) }

// displayValue returns the text of a string, integer, boolean, or list value,
// with a list in brackets. It returns the unset marker for a nil pointer, a
// nil list, and an empty string.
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

// ellipsisKey is the catalog key of the mark that stands where a text list
// leaves part of a value out.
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
