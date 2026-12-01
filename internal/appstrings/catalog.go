// Package appstrings provides the embedded product messages.
package appstrings

import (
	_ "embed"
	"strings"

	"github.com/BurntSushi/toml"
)

// document is the embedded copy catalog, in TOML.
//
//go:embed app-strings.toml
var document string

// catalog indexes each product message by section and name.
var catalog = readCatalog() //nolint:gochecknoglobals // Parsed once from embedded copy and read without mutation.

// readCatalog returns the embedded product messages indexed by section and
// name. It panics if the document cannot be decoded.
func readCatalog() map[string]map[string]string {
	var messages map[string]map[string]string
	if _, err := toml.Decode(document, &messages); err != nil {
		panic(err)
	}

	return messages
}

// Text returns the copy for a key of the form "section.name". It panics when
// the catalog has no such key.
func Text(key string) string {
	section, name, _ := strings.Cut(key, ".")

	message, ok := catalog[section][name]
	if !ok {
		panic(key)
	}

	return message
}
