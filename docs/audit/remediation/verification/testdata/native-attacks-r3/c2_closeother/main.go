package main

import (
	"fmt"
	"os"
	"reflect"
)

func main() {
	a := make([]byte, 8)
	fmt.Println(reflect.TypeOf(a))
	f, _ := os.Open("/dev/null")
	f.Close()
	ch := make(chan int, 1)
	ch <- 1
	close(ch)
	a = nil
}
