package theme

import (
	"bytes"
	"strings"
	"testing"
)

func TestTheme(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Chdir(t.TempDir())
	for _, step := range []struct{ args, want, wantErr string }{
		{"", "*  vivid", ""},
		{"mono", "Theme set to mono", ""},
		{"", "*  mono", ""},
		{"vivid --here", "Theme set to vivid in this directory", ""},
		{"", "*  vivid", ""},
		{"mono", "has its own theme, vivid", ""},
		{"--reset --here", "no longer has its own", ""},
		{"", "*  mono", ""},
		{"--reset", "Theme reset to vivid", ""},
		{"", "*  vivid", ""},
		{"loud", "", "use vivid or mono"},
		{"--here", "", "--here"},
		{"vivid --reset", "", "--reset"},
	} {
		var out bytes.Buffer
		cmd := NewCommand()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(strings.Fields(step.args))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := cmd.ExecuteContext(t.Context())
		if step.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), step.wantErr) {
				t.Errorf("%q: got error %v, want %q", step.args, err, step.wantErr)
			}
		} else if err != nil || !strings.Contains(out.String(), step.want) {
			t.Errorf("%q: got %q, error %v, want %q", step.args, out.String(), err, step.want)
		}
	}
}
