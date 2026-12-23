package lib

type Log[T string | []byte] struct{ Lines []T }

func (l *Log[T]) Run(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.Lines = append(l.Lines, T(b))
	}
}
