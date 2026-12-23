package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
)

func fill(b []byte, x byte) int {
	s := 0
	for i := range b {
		s += int(b[i])
		b[i] = x
	}
	return s
}

func main() {
	log.SetFlags(log.Lshortfile)
	log.SetOutput(os.Stdout)
	for i := 0; i < 3; i++ {
		b := make([]byte, 100+i)
		fmt.Println(fill(b, byte(i)), len(b), cap(b))
	}
	log.Println("done")
	_, _, line, _ := runtime.Caller(0)
	fmt.Println(line)
}
