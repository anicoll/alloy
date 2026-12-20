package main
import ("time"; "reflect")
var _ = reflect.ValueOf

func main() {
	a := make([]byte, 64); ka := a
	done := make(chan int)
	go func() { _ = ka[0] }()
	go func() { close(done) }()
	time.Sleep(50*time.Millisecond)
	_, ok := <-done
	_ = ok
	a = nil
}
