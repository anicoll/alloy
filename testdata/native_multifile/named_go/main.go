package main

func main() {
	b := make([]byte, 8)
	b[0] = 1
	done := make(chan int)
	go worker(b, done)
	b = nil
	<-done
}
