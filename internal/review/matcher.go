package review

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/bmatcuk/doublestar/v4"
)

// requestMatcher tracks which rule first protects an item affected by a
// request.
//   - rules: the prepared patterns in configuration order.
//   - volume: the source’s Windows drive or share, or empty on other systems.
//   - ignoresCase: the recorded case sensitivity of each directory checked.
//   - source: the request’s source path.
//   - protectingRule: the index of the earliest matching rule, or the number of rules if none matched.
//   - unreadableDirectories: the paths that could not be inspected during the source walk.
type requestMatcher struct {
	rules                 []rule
	volume                string
	ignoresCase           map[string]bool
	source                string
	protectingRule        int
	unreadableDirectories []string
}

// visitItem records an inspection failure or updates the matcher’s earliest
// rule for an item below the source. It requests that the walk skip directories
// with no possible earlier match and stop once the first configured rule
// matches.
func (matcher *requestMatcher) visitItem(itemPath string, directoryEntry fs.DirEntry, err error) error {
	if err != nil {
		matcher.unreadableDirectories = append(matcher.unreadableDirectories, itemPath)

		return nil //nolint:nilerr // An unreadable directory is recorded, and the walk continues with what can be read.
	}

	_, pathNames := splitPath(itemPath)
	if itemPath != matcher.source {
		matcher.protectingRule = matcher.findRule(pathNames, matcher.protectingRule)
	}

	if matcher.protectingRule == 0 {
		return filepath.SkipAll
	}

	if directoryEntry.IsDir() && !matcher.readsDirectory(pathNames) {
		return filepath.SkipDir
	}

	return nil
}

// readsDirectory reports whether an earlier rule could match a descendant of
// the supplied directory.
func (matcher *requestMatcher) readsDirectory(directoryNames []string) bool {
	for index := range matcher.protectingRule {
		if matcher.appliesInside(&matcher.rules[index], directoryNames) {
			return true
		}
	}

	return false
}

// appliesInside reports whether the rule could match a descendant of the
// supplied directory. A path pattern must share the volume and the common
// leading directory names with its literal prefix.
func (matcher *requestMatcher) appliesInside(testedRule *rule, directoryNames []string) bool {
	for index := range testedRule.locations {
		ruleLocation := &testedRule.locations[index]
		if !strings.EqualFold(ruleLocation.volume, matcher.volume) {
			continue
		}

		sharesPath := true
		for depth := 0; sharesPath && depth < min(len(directoryNames), len(ruleLocation.fixedPart)); depth++ {
			sharesPath = matcher.isSameName(directoryNames[:depth], directoryNames[depth], ruleLocation.fixedPart[depth])
		}

		if sharesPath {
			return true
		}
	}

	return len(testedRule.locations) == 0
}

// findRule returns the index of the first rule before the limit that matches
// the item with the names, or the limit when none does.
func (matcher *requestMatcher) findRule(pathNames []string, ruleLimit int) int {
	for index := range ruleLimit {
		if matcher.matchesRule(&matcher.rules[index], pathNames) {
			return index
		}
	}

	return ruleLimit
}

// matchesRule reports whether the rule matches the supplied path components. A
// malformed rule always matches. A matching directory-only rule also requires a
// directory or an inspection failure other than a missing path or a
// non-directory parent.
func (matcher *requestMatcher) matchesRule(testedRule *rule, pathNames []string) bool {
	if testedRule.malformed {
		return true
	}

	isMatch := false

	if len(testedRule.locations) == 0 && len(pathNames) > 0 {
		// The root of a volume has no name, so no name pattern matches it.
		parentNames, itemName := pathNames[:len(pathNames)-1], pathNames[len(pathNames)-1]
		isMatch = matcher.matchText(testedRule.nameText, itemName, parentNames, itemName)
	}

	for index := range testedRule.locations {
		isMatch = isMatch || matcher.matchesLocation(&testedRule.locations[index], pathNames)
	}

	if !isMatch || !testedRule.directoriesOnly {
		return isMatch
	}

	itemInfo, err := os.Stat(matcher.itemPath(pathNames))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
	}

	return itemInfo.IsDir()
}

// matchesLocation reports whether the path lies in the pattern’s directory and
// its relative path matches the remaining pattern. It compares each directory
// name using the case sensitivity of its parent.
func (matcher *requestMatcher) matchesLocation(ruleLocation *location, pathNames []string) bool {
	if !strings.EqualFold(ruleLocation.volume, matcher.volume) || len(pathNames) < len(ruleLocation.directory) {
		return false
	}

	for depth, patternName := range ruleLocation.directory {
		if !matcher.isSameName(pathNames[:depth], pathNames[depth], patternName) {
			return false
		}
	}

	remainingNames := pathNames[len(ruleLocation.directory):]
	if len(remainingNames) == 0 && ruleLocation.remainingPattern != "" {
		// The library matches * against no text, though * stands for one name.
		// With a name before the slash on both sides, it keeps that boundary.
		return matcher.matchText(standInName+"/"+ruleLocation.remainingPattern, standInName, nil, "")
	}

	remainingPath := strings.Join(remainingNames, "/")

	for depth, itemName := range slices.Backward(remainingNames) {
		// The deepest name that has letters decides letter case for the whole path.
		// A letter is a character that has another case, as refoldName finds it.
		if refoldName(itemName) != itemName {
			return matcher.matchText(ruleLocation.remainingPattern, remainingPath, pathNames[:len(ruleLocation.directory)+depth], itemName)
		}
	}

	return matcher.matchText(ruleLocation.remainingPattern, remainingPath, nil, "")
}

// matchText reports whether the complete path text matches the pattern, using
// the item’s parent directory to determine case sensitivity. It also reports a
// match when the pattern cannot be evaluated.
func (matcher *requestMatcher) matchText(patternText, pathText string, parentNames []string, itemName string) bool {
	if itemName != "" && matcher.ignoresLetterCase(parentNames, itemName) {
		patternText, pathText = strings.ToLower(patternText), strings.ToLower(pathText)
	}

	// For some names, the library rejects a pattern that ValidatePattern
	// accepted, such as a negated set that lists a brace. The pattern cannot be
	// judged for that item, so the request needs approval.
	isMatch, err := doublestar.Match(patternText, pathText)

	return isMatch || err != nil
}

// isSameName reports whether the item name and the literal pattern name match
// under the case sensitivity of their parent directory.
func (matcher *requestMatcher) isSameName(parentNames []string, itemName, patternName string) bool {
	if itemName == patternName {
		return true
	}

	//lint:ignore SA6005 Names are compared in small letters, as pattern text is; strings.EqualFold folds some characters differently.
	return strings.ToLower(itemName) == strings.ToLower(patternName) && matcher.ignoresLetterCase(parentNames, itemName) //nolint:gocritic,staticcheck // The directive above gives the reason.
}

// ignoresLetterCase reports whether alternate spellings of the item identify
// the same file in its parent directory. It remembers conclusive results in the
// matcher’s directory map and returns false when the check is inconclusive.
func (matcher *requestMatcher) ignoresLetterCase(parentNames []string, itemName string) bool {
	directory := matcher.itemPath(parentNames)
	if ignoresCase, isKnown := matcher.ignoresCase[directory]; isKnown {
		return ignoresCase
	}

	itemInfo, err := os.Lstat(filepath.Join(directory, itemName))
	if err != nil {
		return false
	}

	settlingName := respellName(itemName)
	for _, respelledName := range []string{settlingName, strings.ToUpper(itemName), strings.ToLower(itemName), refoldName(itemName)} {
		if respelledName == itemName {
			continue
		}

		if respelledInfo, err := os.Lstat(filepath.Join(directory, respelledName)); err == nil && os.SameFile(itemInfo, respelledInfo) {
			matcher.ignoresCase[directory] = true

			return true
		}
	}

	if settlingName != itemName {
		matcher.ignoresCase[directory] = false
	}

	return false
}

// respellName swaps the case of each letter whose case conversion can be
// reversed. It returns the resulting name with all other characters unchanged.
func respellName(itemName string) string {
	letters := []rune(itemName)
	for index, letter := range letters {
		capitalLetter, smallLetter := unicode.ToUpper(letter), unicode.ToLower(letter)

		switch {
		case capitalLetter != letter && unicode.ToLower(capitalLetter) == letter:
			letters[index] = capitalLetter
		case smallLetter != letter && unicode.ToUpper(smallLetter) == letter:
			letters[index] = smallLetter
		}
	}

	return string(letters)
}

// refoldName returns the name with each character replaced by the next
// character in its Unicode case-folding cycle.
func refoldName(itemName string) string {
	letters := []rune(itemName)
	for index, letter := range letters {
		letters[index] = unicode.SimpleFold(letter)
	}

	return string(letters)
}

// standInName is a plain name that stands in for a directory when the library
// is asked whether a pattern matches the directory itself.
const standInName = "directory"

// itemPath returns the path of the item with the names on the matcher's
// volume.
func (matcher *requestMatcher) itemPath(pathNames []string) string {
	return filepath.FromSlash(matcher.volume + "/" + strings.Join(pathNames, "/"))
}
