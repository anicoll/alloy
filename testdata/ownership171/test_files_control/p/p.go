// Package p has a promoted method that its test file does not hide.
package p

type base struct{ n int }

func (b *base) Take(p []byte) { b.n += len(p) }

type Meter struct{ base }

func (m *Meter) N() int { return m.n }
