//go:build !windows

package main

func fl(ms []string) int {
	t := 0
	for _, m := range ms {
		buf := make([]byte, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(c)
		}
	}
	return t
}
