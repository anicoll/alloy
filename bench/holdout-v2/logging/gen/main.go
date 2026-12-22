// Command gen writes testdata/requests.jsonl from a fixed seed. Run from the
// module directory.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
)

func main() {
	r := rand.New(rand.NewPCG(119, 4))
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	methods := []string{"GET", "GET", "GET", "POST", "PUT", "DELETE"}
	paths := []string{"/healthz", "/api/v1/users/%d", "/api/v1/orders/%d/items", "/static/app.%d.js", "/search?q=term%d"}
	agents := []string{"curl/8.9.1", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36", "kube-probe/1.31", "Go-http-client/2.0"}
	statuses := []int{200, 200, 200, 200, 201, 204, 304, 400, 404, 500, 503}
	tags := []string{"cache-hit", "cache-miss", "eu-west-1", "us-east-1", "canary", "retry"}
	f, err := os.Create("testdata/requests.jsonl")
	if err != nil {
		panic(err)
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for range 2000 {
		t := []string{}
		for range r.IntN(4) {
			t = append(t, pick(tags))
		}
		path := paths[r.IntN(len(paths))]
		if path != "/healthz" {
			path = fmt.Sprintf(path, r.IntN(100000))
		}
		err := enc.Encode(map[string]any{
			"id": fmt.Sprintf("%016x", r.Uint64()), "method": pick(methods), "path": path,
			"status": statuses[r.IntN(len(statuses))], "duration_us": 50 + r.IntN(200000),
			"bytes": r.IntN(1 << 20), "user_agent": pick(agents), "tags": t,
		})
		if err != nil {
			panic(err)
		}
	}
	if err := w.Flush(); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}
