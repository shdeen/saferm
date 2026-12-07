// Package release reports the version of the running build.
package release

import (
	"runtime/debug"
	"strings"
)

// releaseVersion is the version that a release build sets through the linker flag
// -X github.com/shdeen/saferm/internal/release.releaseVersion=<version>. Go's build
// information carries no version of 2 or higher for a module path without a major
// version suffix, so a release build supplies its version here.
var releaseVersion string //nolint:gochecknoglobals // The linker can set only a package-level string variable.

// Version returns the release version that the linker set for a release build. For any
// other build, it returns the version of the main module in the build information,
// without its leading "v", or an empty string for a build that carries no module version.
func Version() string {
	if releaseVersion != "" {
		return releaseVersion
	}

	buildInfo, isRead := debug.ReadBuildInfo()
	if !isRead {
		return ""
	}

	return strings.TrimPrefix(buildInfo.Main.Version, "v")
}
