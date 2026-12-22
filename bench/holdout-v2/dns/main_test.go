package main

import (
	"testing"

	"holdoutv2/harness"
)

func TestPinnedOutput(t *testing.T) { harness.TestPinned(t, spec, "stock", "hand") }
