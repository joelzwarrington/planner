package planner

import (
	"runtime/debug"
	"strings"
)

// Version returns the version that the running command was built from, such as
// v1.2.0. In development it's the commit, such as 86accea, followed by +dirty if
// there were other changes. Go gets them from the module or git.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(devel)"
	}
	return version(info)
}

func version(info *debug.BuildInfo) string {
	const (
		devel = "(devel)" // which Go uses too
		dirty = "+dirty"
	)
	v := info.Main.Version
	if v == "" {
		v = devel
	}
	var commit string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if len(commit) < 12 {
		return v // such as with go run, or if it was downloaded as a module
	}
	// Without a tag, Go makes up a version that has the start of the commit.
	if v != devel && !modified && !strings.Contains(v, commit[:12]) {
		return v
	}
	if modified {
		return commit[:7] + dirty
	}
	return commit[:7]
}
