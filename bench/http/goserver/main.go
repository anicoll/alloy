// The Go side of the comparison with server.alloy.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Hello, World!"))
	})
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		id := r.PathValue("id")
		fmt.Fprintf(w, "{\"id\":%q,\"name\":\"user-%s\",\"agent\":%q,\"tags\":[", id, id, r.Header.Get("User-Agent"))
		for i := 0; i < 10; i++ {
			if i > 0 {
				w.Write([]byte(","))
			}
			fmt.Fprintf(w, "%d", i*i)
		}
		w.Write([]byte("]}"))
	})
	port := os.Getenv("PORT")
	if port == "" {
		port = "18081"
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:"+port, mux))
}
