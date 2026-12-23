// Package dep is used by the module in "uses dep".
package dep

var first []byte

// Look keeps the first buffer it is given.
func Look(b []byte) {
	if first == nil {
		first = b[2:4]
	}
}

// First returns a copy of what Look kept.
func First() string { return string(first) }
