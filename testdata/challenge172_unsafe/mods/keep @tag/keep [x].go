//go:build extra

package main

var first []byte

// take hides base.take in this build, so the same call in run comes here.
func (m *meter) take(p []byte) {
	m.base.take(p)
	if first == nil {
		first = p
	}
}
