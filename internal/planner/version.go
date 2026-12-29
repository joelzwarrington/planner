package planner

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// dev is the version of a build that isn't a release.
const dev = "dev"

// pseudoVersion matches the end of a version that Go makes up for a commit
// without a tag, such as v0.0.0-20261223205458-86acceae7c61.
var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)

// Version returns the release that the running command was built from, such as
// v1.2.0, or dev if it wasn't built from one or there were other changes. Go gets
// it from the module or git.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return dev
	}
	return version(info.Main.Version)
}

func version(v string) string {
	if !strings.HasPrefix(v, "v") || strings.HasSuffix(v, "+dirty") || pseudoVersion.MatchString(v) {
		return dev
	}
	return v
}
