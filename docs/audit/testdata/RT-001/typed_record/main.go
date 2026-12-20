package main

import (
	"encoding/json"
	"fmt"
	"runtime"
)

type Blob struct{ Data []byte }

type Rec struct {
	ID    int
	Child *Blob
}

func heap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func serve(reqs <-chan []byte, done chan<- struct{}) {
	for b := range reqs {
		fmt.Println("heap MiB at top of iteration (previous request is finished):", heap())
		r := &Rec{}
		if err := json.Unmarshal(b, r); err != nil {
			panic(err)
		}
		fmt.Println("handled", r.ID, len(r.Child.Data))
	}
	done <- struct{}{}
}

func main() {
	reqs := make(chan []byte)
	done := make(chan struct{})
	go serve(reqs, done)
	big, _ := json.Marshal(&Blob{Data: make([]byte, 24<<20)})
	for i := 1; i <= 3; i++ {
		msg := append([]byte(fmt.Sprintf(`{"ID":%d,"Child":`, i)), big...)
		msg = append(msg, '}')
		reqs <- msg
	}
	msg := []byte(nil)
	_ = msg
	close(reqs)
	<-done
	fmt.Println("final heap MiB:", heap())
}
