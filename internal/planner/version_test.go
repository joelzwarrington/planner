package planner

import (
	"runtime/debug"
	"testing"
)

func TestVersion(t *testing.T) {
	const commit = "86acceae7c61aede63ee25563c561467c2de3891"
	for _, tt := range []struct{ name, version, commit, modified, want string }{
		{"release", "v1.2.0", commit, "false", "v1.2.0"},
		{"changed release", "v1.2.0+dirty", commit, "true", "86accea+dirty"},
		{"commit", "v1.2.1-0.20261223205458-86acceae7c61", commit, "false", "86accea"},
		{"changed commit", "v0.0.0-20261223205458-86acceae7c61+dirty", commit, "true", "86accea+dirty"},
		{"only commit", "(devel)", commit, "false", "86accea"},
		{"module", "v1.2.0", "", "", "v1.2.0"},
		{"go run", "(devel)", "", "", "(devel)"},
		{"nothing", "", "", "", "(devel)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info := &debug.BuildInfo{Main: debug.Module{Version: tt.version}}
			if tt.commit != "" {
				info.Settings = []debug.BuildSetting{{Key: "vcs.revision", Value: tt.commit}, {Key: "vcs.modified", Value: tt.modified}}
			}
			if got := version(info); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
