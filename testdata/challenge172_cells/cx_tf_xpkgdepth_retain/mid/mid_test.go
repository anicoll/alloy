package mid_test

import (
	"testing"

	"example.com/cx_tf_xpkgdepth_retain/app"
	"example.com/cx_tf_xpkgdepth_retain/base"
	"example.com/cx_tf_xpkgdepth_retain/mid"
)

func TestRun(t *testing.T) {
	got := app.Run([]int{5, 3, 4, 5})*100000 + (base.Quiet{}).Touch(mid.Kept)
	if got != 542505015 {
		t.Fatalf("got %d, want %d", got, 542505015)
	}
}
