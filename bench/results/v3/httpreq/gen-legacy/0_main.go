// Command httpreq is an HTTP request-processing workload: it parses
// serialised requests with net/http and reads each body into a per-request
// buffer. One operation handles a batch of 16 requests.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/anicoll/alloy/bench/internal/measure"
)

const batch = 16

func consume(b []byte) {
	h := uint64(1469598103934665603)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	measure.Mix(h)
}

func handle(raw [][]byte) {
	var alloyReuseStorage []byte
	for _, r := range raw {
		req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(r)))
		if err != nil {
			panic(err)
		}
		alloyReuseN := req.ContentLength
		var body []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			body = alloyReuseStorage[:alloyReuseN:alloyReuseN]
			for alloyReuseI := range body {
				body[alloyReuseI] = 0
			}
		} else {
			body = make([]byte, alloyReuseN)
		}
		if _, err := io.ReadFull(req.Body, body); err != nil {
			panic(err)
		}
		consume(body)
		measure.Mix(uint64(len(req.Header)))
	}
}

func handleHand(raw [][]byte) {
	var storage []byte
	for _, r := range raw {
		req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(r)))
		if err != nil {
			panic(err)
		}
		if int64(cap(storage)) < req.ContentLength {
			storage = make([]byte, req.ContentLength)
		}
		body := storage[:req.ContentLength]
		if _, err := io.ReadFull(req.Body, body); err != nil {
			panic(err)
		}
		consume(body)
		measure.Mix(uint64(len(req.Header)))
	}
}

func buildRequests(n int, seed int64) [][]byte {
	r := measure.NewRand(seed)
	out := make([][]byte, n)
	for i := range out {
		body := make([]byte, 128+int(r.Next()%16000))
		for j := range body {
			body[j] = byte('a' + r.Next()%26)
		}
		out[i] = fmt.Appendf(nil, "POST /items/%d?x=%d HTTP/1.1\r\nHost: example.test\r\nUser-Agent: bench\r\nAccept: */*\r\nContent-Type: text/plain\r\nX-Request-Id: %016x\r\nContent-Length: %d\r\n\r\n%s",
			i, r.Next()%100, r.Next(), len(body), body)
	}
	return out
}

func main() {
	f := measure.Register()
	flag.Parse()
	run := handle
	switch f.Mode {
	case "stock":
	case "hand-reuse":
		run = handleHand
	default:
		panic("unknown mode " + f.Mode)
	}
	reqs := buildRequests(512, f.Seed)
	measure.Run("httpreq", f, func(i int) {
		start := (i * batch) % (len(reqs) - batch)
		run(reqs[start : start+batch])
	})
}

// alloyReuseMaxRetain bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain = 1048576
