// Package use is the caller that was analysed.
package use

import "example.com/nx/nx_internal_package/internal/lib"

// Total counts bytes.
func Total() int { return lib.Size([]int{3, 3, 2}) }
