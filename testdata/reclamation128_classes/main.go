// Command reclamation128classes holds the ownership shapes of issue #128 section 3
// that need a program of their own: a WaitGroup join is only proven when no other
// group in the program is added to.
package main

import "sync"

var total int

func consume(p []byte) {
	for _, c := range p {
		total += int(c)
	}
}

func Borrow(n int) {
	data := make([]byte, n)
	data[0] = 3
	var wg sync.WaitGroup
	wg.Add(1)
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		consume(p)
	}(data, &wg)
	wg.Wait()
}

func mk(n int) []byte {
	b := make([]byte, n)
	b[0] = 1
	return b
}

func Returned(n int) {
	d := mk(n)
	consume(d)
}

func worker(p []byte) { consume(p) }

func Transfer(n int) {
	data := make([]byte, n)
	data[0] = 2
	go worker(data)
}

// Borrowed external storage: the header allocates nothing.
func Header(d []byte) []byte { return d[:2] }

type Doc struct {
	Lines [][]byte
	Raw   []byte
}

func parse(in []byte) *Doc {
	d := &Doc{Raw: in}
	for i := 0; i+1 < len(in); i += 2 {
		d.Lines = append(d.Lines, in[i:i+2])
	}
	return d
}

func Aggregate(in []byte) {
	doc := parse(in)
	for _, l := range doc.Lines {
		consume(l)
	}
}

func main() {
	Borrow(8)
	Returned(8)
	Transfer(8)
	consume(Header(make([]byte, 8)))
	Aggregate([]byte("abcdef"))
	println(total)
}
