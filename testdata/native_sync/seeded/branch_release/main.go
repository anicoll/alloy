package main

// The release happens only on one branch, and a surviving alias is read
// afterwards.

func main() {
	data := make([]byte, 64)
	keep := data

	if len(data) > 32 {
		data = nil // branch-specific release
	}
	_ = keep[0]
}
