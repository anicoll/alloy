package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
)

var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func measure() {
	if h := heapMiB(); h > peak {
		peak = h
	}
}

func use(buf []byte) {
	for j := 0; j < len(buf); j += 4096 {
		buf[j] = byte(j)
	}
	sum += int(buf[4096])
}

type H struct{}

func (H) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	depth := 100
	if v := r.Header.Get("D"); v != "" {
		fmt.Sscan(v, &depth)
	}
	walk(depth, w)
}

var mux = http.NewServeMux()

func init() { mux.Handle("/", H{}) }
func walk(depth int, w http.ResponseWriter) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("D", fmt.Sprint(depth-1))
			mux.ServeHTTP(w, req)
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}

func main() {
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	fmt.Println("heap MiB at deepest point:", peak, sum)
}
