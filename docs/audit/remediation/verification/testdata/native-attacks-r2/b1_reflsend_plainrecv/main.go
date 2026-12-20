package main
import ("time"; "reflect")
var _ = reflect.ValueOf

func main() {
	a := make([]byte, 64); ka := a
	done := make(chan int, 2)
	go func() { _ = ka[0]; reflect.ValueOf(done).Send(reflect.ValueOf(1)) }()
	time.Sleep(50*time.Millisecond)
	<-done
	a = nil
}
