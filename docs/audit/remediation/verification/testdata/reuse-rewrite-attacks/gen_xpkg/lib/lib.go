package lib

type Keeper interface{ Keep(b []byte) }

func Run[T Keeper](t T, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = byte('a' + i)
		t.Keep(buf)
	}
}
