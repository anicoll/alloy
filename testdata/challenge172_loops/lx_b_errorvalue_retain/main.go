// lx_b_errorvalue_retain: an error value wraps the offending bytes and is
// formatted after the loop.
package main

import (
	"errors"
	"fmt"
)

type badRow struct{ data []byte }

func (e *badRow) Error() string { return "bad row " + string(e.data) }

func check(b []byte) error {
	if b[0] == '#' {
		return &badRow{b}
	}
	return nil
}

func main() {
	rows := []string{"#one", "good", "#two", "fine"}
	var errs error
	for _, r := range rows {
		b := make([]byte, len(r))
		copy(b, r)
		errs = errors.Join(errs, check(b))
	}
	fmt.Println(errs)
}
