package a

type A struct{ Out []string }

func (a *A) Run(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		a.Out = append(a.Out, string(b))
	}
}
