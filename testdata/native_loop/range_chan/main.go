package main

// A range over a channel receives each element: the producer's accesses
// before each send are ordered before the consumer's work in the loop.

func main() {
	data := make([]byte, 64)
	ch := make(chan int)

	go func() {
		for i := 0; i < 3; i++ {
			_ = data[i]
			ch <- i
		}
		close(ch)
	}()

	sum := 0
	for v := range ch {
		sum += v
	}
	_ = data[0]
	println(sum)
}
