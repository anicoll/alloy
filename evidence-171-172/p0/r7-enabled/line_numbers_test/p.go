package p

import "runtime"

func Dirty(b []byte) int { s := 0; for i := range b { s += int(b[i]); b[i] = 0xff }; return s }

func Sum(n int) (t int) {
	for i := 0; i < n; i++ {
		b := make([]byte, n)
		t += Dirty(b)
	}
	return t
}

func Where() int { _, _, l, _ := runtime.Caller(0); return l }
