// Fixture for per-iteration lifetime analysis. Each function allocates one
// slice inside a loop; its name encodes the expected verdict and the test
// checks it (see internal/iterlife).
package main

import (
	"fmt"
	"io"
)

var sink int
var global []byte
var all [][]byte
var keep []byte

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

func checksum(b []byte) int {
	n := 0
	for _, c := range b {
		n += int(c)
	}
	return n
}

func parseHeader(b []byte) { sink += len(b) }

func retain(b []byte) { keep = b }

// ---- eligible ----

func p_copy(messages [][]byte) int {
	total := 0
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)

		total += checksum(buffer)
	}
	return total
}

func p_alias(n int) {
	for i := 0; i < n; i++ {
		data := make([]byte, 4096)
		header := data[:16]
		payload := data[16:]

		parseHeader(header)
		consume(payload)
	}
}

func p_fullslice(n int) {
	for i := 0; i < n; i++ {
		data := make([]byte, 64)
		part := data[8:16:24]
		consume(part)
	}
}

func p_control(messages [][]byte) int {
	total := 0
outer:
	for i, m := range messages {
		for j := 0; j < 3; j++ {
			buf := make([]byte, len(m)+j)
			copy(buf, m)
			if i == 1 {
				continue outer
			}
			if len(buf) > 100 {
				break outer
			}
			if j == 2 {
				return total + checksum(buf)
			}
			total += checksum(buf)
		}
	}
	return total
}

func p_merge(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 32)
		view := buf
		if i%2 == 0 {
			view = buf[:8]
		}
		consume(view)
	}
}

func p_element(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		buf[i%8] = 1
		sink += int(buf[(i+1)%8]) + len(buf) + cap(buf)
		clear(buf)
	}
}

func p_string(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = 'a'
		sink += len(string(buf))
	}
}

func p_defer_elsewhere(n int) {
	defer fmt.Println("done")
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		consume(buf)
	}
}

// ---- eligible only under the io no-retain contract ----

func c_writer(w io.Writer, blocks [][]byte) {
	for _, blk := range blocks {
		buf := make([]byte, len(blk))
		copy(buf, blk)
		w.Write(buf)
	}
}

// ---- ineligible ----

func n_loop_carried(messages [][]byte) {
	var previous []byte
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)

		consume(previous)

		previous = buffer
	}
}

func n_outlives(n int) []byte {
	var last []byte
	for i := 0; i < n; i++ {
		last = make([]byte, 4)
	}
	return last
}

func n_global(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		global = buf
	}
}

func n_append(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		all = append(all, buf)
	}
}

func n_append_spread(n int) {
	var dst []byte
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		dst = append(dst, buf...)
	}
	sink += len(dst)
}

func n_closure(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		f := func() { consume(buf) }
		f()
	}
}

func n_goroutine(n int) {
	done := make(chan bool)
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		go func() { consume(buf); done <- true }()
		<-done
	}
}

func n_go_arg(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		go consume(buf)
	}
}

func n_return(n int) []byte {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		if i == 3 {
			return buf
		}
	}
	return nil
}

func n_retaining_callee(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		retain(buf)
	}
}

func n_boxed(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		fmt.Println(buf)
	}
}

func n_send(n int) {
	ch := make(chan []byte, 4)
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		ch <- buf
	}
}

func n_defer(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		defer consume(buf)
	}
}

func n_stored_alias(n int) {
	var holder struct{ b []byte }
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		holder.b = buf[:2]
	}
	sink += len(holder.b)
}

func n_address(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		p := &buf[1]
		keep = (*[1]byte)(buf[:1])[:]
		*p = 1
	}
}

func n_nonconforming_concrete(w *badWriter, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		w.Write(buf)
	}
}

type badWriter struct{ last []byte }

func (w *badWriter) Write(p []byte) (int, error) { w.last = p; return len(p), nil }

type goodWriter struct{ n int }

func (w *goodWriter) Write(p []byte) (int, error) { w.n += len(p); return len(p), nil }

func p_conforming_concrete(w *goodWriter, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		w.Write(buf)
	}
}

func main() {
	p_copy([][]byte{[]byte("a")})
	fmt.Println(sink)
}
