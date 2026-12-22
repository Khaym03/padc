package version

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestFillFromBuildInfo(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v0.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "1234567890abcdef1234"},
			{Key: "vcs.time", Value: "2026-12-21T22:00:00Z"},
			{Key: "vcs.modified", Value: "true"},
		},
	}

	var info Info
	fill(&info, bi)

	if info.Version != "v0.2.3" {
		t.Fatalf("Version = %q, want %q", info.Version, "v0.2.3")
	}
	if info.Commit != "1234567890abcdef1234" {
		t.Fatalf("Commit = %q, want %q", info.Commit, "1234567890abcdef1234")
	}
	if info.Date != "2026-12-21T22:00:00Z" {
		t.Fatalf("Date = %q, want %q", info.Date, "2026-12-21T22:00:00Z")
	}
	if !info.Modified {
		t.Fatal("Modified = false, want true")
	}
}

func TestFillIgnoresDevelAndPreservesOverrides(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "from-vcs"},
			{Key: "vcs.time", Value: "2026-12-21T22:00:00Z"},
		},
	}

	info := Info{
		Commit: "from-ldflags",
		Date:   "2026-01-01T00:00:00Z",
	}
	fill(&info, bi)

	if info.Version != "" {
		t.Fatalf("Version = %q, want empty (devel ignored)", info.Version)
	}
	if info.Commit != "from-ldflags" {
		t.Fatalf("Commit = %q, want %q", info.Commit, "from-ldflags")
	}
	if info.Date != "2026-01-01T00:00:00Z" {
		t.Fatalf("Date = %q, want %q", info.Date, "2026-01-01T00:00:00Z")
	}
}

func TestFillNilBuildInfo(t *testing.T) {
	info := Info{Version: "v1.0.0"}
	fill(&info, nil)
	if info.Version != "v1.0.0" {
		t.Fatalf("Version = %q, want %q", info.Version, "v1.0.0")
	}
}

func TestInfoString(t *testing.T) {
	tests := []struct {
		name string
		info Info
		want string
	}{
		{
			name: "missing commit and date",
			info: Info{Version: "dev", GoVersion: "go1.27.0"},
			want: "dev (commit unknown, built unknown, go1.27.0)",
		},
		{
			name: "short commit clean",
			info: Info{Version: "v0.1.0", Commit: "abc1234", Date: "2026-12-21T10:00:00Z", GoVersion: "go1.27.0"},
			want: "v0.1.0 (commit abc1234, built 2026-12-21T10:00:00Z, go1.27.0)",
		},
		{
			name: "long commit truncated and dirty",
			info: Info{Version: "v0.1.0", Commit: "0123456789abcdef", Date: "2026-12-21T10:00:00Z", Modified: true, GoVersion: "go1.27.0"},
			want: "v0.1.0 (commit 0123456789ab-dirty, built 2026-12-21T10:00:00Z, go1.27.0)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.info.String(); got != tc.want {
				t.Fatalf("String() = %q, want %q", got, tc.want)
			}
			if got := tc.info.Short(); got != tc.info.Version {
				t.Fatalf("Short() = %q, want %q", got, tc.info.Version)
			}
		})
	}
}

func TestGetDefaults(t *testing.T) {
	info := Get()
	if info.Version == "" {
		t.Fatal("Get().Version is empty")
	}
	if !strings.HasPrefix(info.GoVersion, "go") {
		t.Fatalf("Get().GoVersion = %q, want go* prefix", info.GoVersion)
	}
}
