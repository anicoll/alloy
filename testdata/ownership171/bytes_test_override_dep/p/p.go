// Package p has the type whose method its test file hides.
package p

type base struct{ n int }

func (b *base) Take(p []byte) { b.n += len(p) }

type Meter struct{ base }
