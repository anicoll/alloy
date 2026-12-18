package main

var sink *int

func fresh() *int {
	p := new(int)
	*p = 7
	return p
}

func passThrough(x *int) *int { return x }

func storeGlobal(x *int) { sink = x }

func readBack(x *int) int { return *x }

func consumeP(p *int, out chan<- int) {
	v := *p
	out <- v
}

func spawnP(p *int, out chan<- int) { go consumeP(p, out) }

func readSlice(p []byte) byte { return p[0] }

func sendSlice(p []byte, out chan<- []byte) { out <- p }

func recP(x *int, n int) *int {
	if n <= 0 {
		return x
	}
	return recP(x, n-1)
}

func main() {
	out := make(chan int, 1)
	spawnP(fresh(), out)
	_ = readBack(fresh())
	_ = readSlice([]byte{1})
	<-out
}
