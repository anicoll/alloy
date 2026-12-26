package main

import (
	"runtime/debug"
	"strings"
	"testing"

	"github.com/anicoll/alloy/mod"
)

func TestFormatVersion(t *testing.T) {
	info := func(mainVersion string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: mainVersion}, Settings: settings}
	}
	tests := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		want    string
	}{
		{"stamped release wins", "0.2.0", info("v0.1.0"), "alloyc version 0.2.0"},
		{"stamped with v prefix", "v0.2.0", nil, "alloyc version 0.2.0"},
		{"exact module release", "", info("v0.2.0"), "alloyc version 0.2.0"},
		{"exact module release bare", "", info("1.10.3"), "alloyc version 1.10.3"},
		{"pseudo-version commit", "", info("v0.0.0-20260101000000-abcdef0123456"), "alloyc version 0.1.0 (abcdef012345)"},
		{"pseudo-version long hash truncated", "", info("v0.1.0-20260101000000-1234567890abcdef"), "alloyc version 0.1.0 (1234567890ab)"},
		{"vcs revision", "", info("(devel)", debug.BuildSetting{Key: "vcs.revision", Value: "0123456789abcdef"}), "alloyc version 0.1.0 (0123456789ab)"},
		{"vcs revision short", "", info("(devel)", debug.BuildSetting{Key: "vcs.revision", Value: "abc1234"}), "alloyc version 0.1.0 (abc1234)"},
		{"pseudo beats vcs", "", info("v0.0.0-20260101000000-abcdef0123456", debug.BuildSetting{Key: "vcs.revision", Value: "0123456789abcdef"}), "alloyc version 0.1.0 (abcdef012345)"},
		{"other setting ignored", "", info("(devel)", debug.BuildSetting{Key: "vcs.time", Value: "2026-01-01T00:00:00Z"}), "alloyc version 0.1.0"},
		{"non-hex suffix is not a commit", "", info("v0.1.0-20260101-rc1"), "alloyc version 0.1.0"},
		{"no info", "", nil, "alloyc version 0.1.0"},
		{"devel only", "", info("(devel)"), "alloyc version 0.1.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatVersion(tc.stamped, tc.info); got != tc.want {
				t.Errorf("formatVersion(%q, %+v) = %q, want %q", tc.stamped, tc.info, got, tc.want)
			}
		})
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for _, v := range []string{"0.1.0", "1.10.3", "0.0.0"} {
		if !isReleaseVersion(v) {
			t.Errorf("isReleaseVersion(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"", "1.2", "1.2.3.4", "1.2.3-rc1", "v1.2.3", "(devel)", "1.x.3"} {
		if isReleaseVersion(v) {
			t.Errorf("isReleaseVersion(%q) = true, want false", v)
		}
	}
}

// An alloy.mod's "alloy" line is compared with mod.Language.
func TestLanguageVersion(t *testing.T) {
	if !strings.HasPrefix(version, mod.Language+".") {
		t.Errorf("version %s is not of language %s", version, mod.Language)
	}
}
