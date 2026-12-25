package main

import (
	"slices"
	"testing"
)

func TestJoinedLevels(t *testing.T) {
	got := joinedLevels([]string{"-O0", "-v", "-O", "2", "-O3", "dir", "-Ox"})
	want := []string{"-O=0", "-v", "-O", "2", "-O=3", "dir", "-Ox"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
