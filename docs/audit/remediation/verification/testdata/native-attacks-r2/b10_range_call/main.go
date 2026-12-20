package main
import "time"
func get(c chan int) chan int { return c }
func main() {
	a := make([]byte, 64); ka := a
	done := make(chan int, 4)
	go func() { done <- 2 }()
	time.Sleep(30*time.Millisecond)
	go func() { _ = ka[0]; done <- 1 }()
	time.Sleep(30*time.Millisecond)
	for v := range get(done) { _ = v; break }
	a = nil
}
