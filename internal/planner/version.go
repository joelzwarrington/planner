package planner

import "runtime/debug"

// Version returns the version that the running command was built from, such as
// v1.2.0. Go gets it from the module or the git tag.
func Version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
