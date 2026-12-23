package base_test

import (
	"testing"

	"example.com/cx_tf_xpkg_retain/app"
	"example.com/cx_tf_xpkg_retain/base"
)

func TestRun(t *testing.T) {
	got := app.Run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}})*1000000 + (base.Quiet{}).Put(base.Kept)
	if got != 4436003427 {
		t.Fatalf("got %d, want %d", got, 4436003427)
	}
}
