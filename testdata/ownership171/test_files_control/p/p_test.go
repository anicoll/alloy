package p

import "testing"

type fake struct{ Meter }

// Take is a method of a type that only this file has.
func (f *fake) Take(p []byte) { f.Meter.Take(p[:1]) }

// Reset has the name of no other method.
func (m *Meter) Reset() { m.n = 0 }

// take is not Take, and the package does not call the builtin min.
func (m *Meter) take(p []byte) int { return min(len(p), 3) }

func min(a, b int) int { return a*0 + b }

func TestTake(t *testing.T) {
	f := &fake{}
	if f.Take(make([]byte, 4)); f.n != 1 || f.take(nil) != 3 {
		t.Error(f.n)
	}
	if f.Reset(); f.n != 0 {
		t.Error(f.n)
	}
}
