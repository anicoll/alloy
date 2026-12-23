package p

// Sum counts the non-nil elements a fresh slice starts with.
func Sum(n int) (stale int) {
	for i := range 4 {
		it := make([]*int, n)
		for _, p := range it {
			if p != nil {
				stale++
			}
		}
		for j := range it {
			it[j] = &i
		}
	}
	return
}
