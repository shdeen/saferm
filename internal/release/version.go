// Package release reports the version of the running build.
package release

import (
	"runtime/debug"
	"strings"
)

// Version returns the version of the main module in the build information,
// without its leading "v". It returns an empty string for a build that carries
// no module version.
func Version() string {
	buildInfo, isRead := debug.ReadBuildInfo()
	if !isRead {
		return ""
	}

	return strings.TrimPrefix(buildInfo.Main.Version, "v")
}
