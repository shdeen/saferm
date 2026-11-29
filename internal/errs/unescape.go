package errs

import (
	"strconv"
	"strings"
)

// Unescape returns the diagnostic with every value that it quotes in Go syntax
// shown as the value itself, between quotation marks. A quoted path therefore
// shows each of its backslashes once. Text outside quoted values, including a
// quotation mark that is never closed, is returned unchanged.
func Unescape(diagnostic string) string {
	var unescaped strings.Builder

	for diagnostic != "" {
		openingQuote := strings.IndexByte(diagnostic, '"')
		if openingQuote < 0 {
			break
		}

		unescaped.WriteString(diagnostic[:openingQuote])
		diagnostic = diagnostic[openingQuote:]

		quotedValue, prefixErr := strconv.QuotedPrefix(diagnostic)

		value, unquoteErr := strconv.Unquote(quotedValue)
		if prefixErr != nil || unquoteErr != nil {
			unescaped.WriteByte('"')

			diagnostic = diagnostic[1:]

			continue
		}

		unescaped.WriteString(`"` + value + `"`)

		diagnostic = diagnostic[len(quotedValue):]
	}

	unescaped.WriteString(diagnostic)

	return unescaped.String()
}
