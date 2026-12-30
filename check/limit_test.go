package check

import (
	"strings"
	"testing"
)

// A function whose borrows never settle must be an error: the errors of the
// last pass were dropped, so it used to be accepted.
func TestPassLimit(t *testing.T) {
	// The second pass is the first to know that the defer is in a loop.
	const src = `func main() {
	for i := range 2 {
		defer fmt.Println(i)
	}
}
`
	if _, errs := checkSrc(t, "t.alloy", program(src)); errs != "" {
		t.Fatal(errs)
	}
	defer func(n int) { maxPasses = n }(maxPasses)
	maxPasses = 1
	_, errs := checkSrc(t, "t.alloy", program(src))
	if !strings.Contains(errs, "internal limit: checking main didn't settle after 1 passes") {
		t.Errorf("got:\n%s", errs)
	}
}
