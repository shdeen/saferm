package review

import (
	"path/filepath"
	"strings"
)

// rule is a configured review pattern prepared for matching.
//   - pattern: the original pattern text to record with a pending action.
//   - malformed: whether the pattern is invalid and protects every item.
//   - directoriesOnly: whether the pattern applies only to directories.
//   - nameText: the text matched against an item’s own name for a name pattern.
//   - locations: the locations where a path pattern applies.
type rule struct {
	pattern         string
	malformed       bool
	directoriesOnly bool
	nameText        string
	locations       []location
}

// location identifies a directory and the part of a review pattern to match
// below it.
//   - volume: the Windows drive or share, or empty on other systems.
//   - directory: the directory names in order from the volume root.
//   - remainingPattern: the pattern for the path below the directory, or empty for the directory itself.
//   - fixedPart: the literal path components shared by possible matches, including the final name of a fully literal pattern.
type location struct {
	volume           string
	directory        []string
	remainingPattern string
	fixedPart        []string
}

// patternCharacters are the characters that give a name a meaning as pattern
// text: the wildcards, the start of a set, the start of alternatives, and the
// backslash.
const patternCharacters = `*?[{\`

// parseRules prepares the patterns for matching items on the volume, in list
// order. It leaves out empty patterns.
func parseRules(patterns []string, home, volume string) []rule {
	rules := make([]rule, 0, len(patterns))

	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}

		parsedRule := rule{pattern: pattern, malformed: Malformed(pattern)}
		if !parsedRule.malformed {
			patternText := filepath.ToSlash(pattern)
			if patternText != "/" && strings.HasSuffix(patternText, "/") {
				parsedRule.directoriesOnly = true
				patternText = strings.TrimSuffix(patternText, "/")
			}

			parsedRule.nameText, parsedRule.locations = parsePatternText(patternText, home, volume)
		}

		rules = append(rules, parsedRule)
	}

	return rules
}

// parsePatternText decides the kind of a pattern from its text, which has no
// trailing slash. For a name pattern it returns the text. For a path pattern
// it returns the places where the pattern applies, measured from the home
// directory, from the pattern's own Windows drive, or from the root of the
// volume.
func parsePatternText(patternText, home, volume string) (nameText string, locations []location) {
	drive := filepath.VolumeName(patternText)

	switch {
	case patternText == "~" || strings.HasPrefix(patternText, "~/"):
		return "", locatePattern(home, patternText[1:])
	case drive != "":
		return "", locatePattern(drive+"/", patternText[len(drive):])
	case strings.Contains(patternText, "/"):
		return "", locatePattern(volume+"/", patternText)
	default:
		return patternText, nil
	}
}

// locatePattern returns the locations where a path pattern applies relative to
// its starting directory. It resolves symbolic links in the literal directory
// prefix. For a fully literal pattern that names a symbolic link, it also
// includes the resolved target when available.
func locatePattern(startDirectory, patternText string) []location {
	patternNames := strings.Split(strings.TrimLeft(patternText, "/"), "/")

	leadingCount := 0
	for leadingCount < len(patternNames) && !strings.ContainsAny(patternNames[leadingCount], patternCharacters) {
		leadingCount++
	}

	spellsOutItem := leadingCount == len(patternNames)
	if spellsOutItem {
		leadingCount--
	}

	directory := resolveLinks(filepath.Join(filepath.FromSlash(startDirectory), filepath.Join(patternNames[:leadingCount]...)))
	remainingPattern := strings.Join(patternNames[leadingCount:], "/")
	locations := []location{newLocation(directory, remainingPattern)}

	if !spellsOutItem {
		return locations
	}

	namedItem := filepath.Join(directory, remainingPattern)
	_, locations[0].fixedPart = splitPath(namedItem)

	if linkTarget := resolveLinks(namedItem); linkTarget != namedItem {
		locations = append(locations, newLocation(linkTarget, ""))
	}

	return locations
}

// newLocation returns a location for the supplied directory and remaining
// pattern text.
func newLocation(directory, remainingPattern string) location {
	volume, directoryNames := splitPath(directory)

	return location{volume: volume, directory: directoryNames, remainingPattern: remainingPattern, fixedPart: directoryNames}
}

// resolveLinks returns the path with its symbolic links resolved, or the path
// as given when it cannot be resolved.
func resolveLinks(path string) string {
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}

	return resolvedPath
}

// splitPath splits a path into its Windows drive or share, which is empty on
// other systems, and the names that follow it.
func splitPath(path string) (volume string, pathNames []string) {
	volume = filepath.VolumeName(path)

	namesText := strings.Trim(filepath.ToSlash(path[len(volume):]), "/")
	if namesText == "" {
		return filepath.ToSlash(volume), []string{}
	}

	return filepath.ToSlash(volume), strings.Split(namesText, "/")
}
