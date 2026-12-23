package main

type L []L

func main() {
	n := 0
	for i := 0; i < 3; i++ {
		x := make([]L, i+1)
		x[0] = L{}
		n += len(x)
	}
	println(n)
}
