package planner

import "testing"

func TestVersion(t *testing.T) {
	for _, tt := range []struct{ name, version, want string }{
		{"release", "v1.2.0", "v1.2.0"},
		{"prerelease", "v1.2.0-rc.1", "v1.2.0-rc.1"},
		{"changed release", "v1.2.0+dirty", "dev"},
		{"commit", "v0.0.0-20261223205458-86acceae7c61", "dev"},
		{"commit after release", "v1.2.1-0.20261223205458-86acceae7c61", "dev"},
		{"commit after prerelease", "v1.2.0-rc.1.0.20261223205458-86acceae7c61", "dev"},
		{"changed commit", "v0.0.0-20261223205458-86acceae7c61+dirty", "dev"},
		{"go run", "(devel)", "dev"},
		{"nothing", "", "dev"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := version(tt.version); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
