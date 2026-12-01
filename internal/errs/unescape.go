package errs

import (
	"strconv"
	"strings"
)

// Unescape decodes valid double-quoted Go strings in a diagnostic and keeps
// their surrounding quotation marks. It copies the remaining text verbatim.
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
