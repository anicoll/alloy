package mid_test

import (
	"testing"

	"example.com/cx_tf_xpkgdepth_retain/app"
	"example.com/cx_tf_xpkgdepth_retain/base"
	"example.com/cx_tf_xpkgdepth_retain/mid"
)

func TestRun(t *testing.T) {
	got := app.Run([]int{5, 3, 7, 6})*100000 + (base.Quiet{}).Touch(mid.Kept)
	if got != 102701005 {
		t.Fatalf("got %d, want %d", got, 102701005)
	}
}
