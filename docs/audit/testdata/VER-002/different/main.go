package main

var sum int

func touch(p []byte) { sum += int(p[0]) }

func touch2(p []byte) { sum += int(p[0]) }

func reader(p []byte, done chan int) { sum += int(p[0]); done <- 1 }

func main() {
	b := make([]byte, 8)
	b[0] = 3
	touch(b)
	touch2(b)
	done := make(chan int, 1)
	go reader(b, done)
}
