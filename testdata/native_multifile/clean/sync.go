package main

func produce(b []byte, done chan<- int) {
	done <- int(b[0])
}

func consume(done <-chan int) {
	n := <-done
	println(n)
}
