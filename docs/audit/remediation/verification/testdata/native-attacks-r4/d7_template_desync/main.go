package main

import (
	"io"
	"text/template"
	"time"
)

type T struct{ n int }

func main() {
	a := &T{1}
	ch := make(chan int, 2)
	ch <- 1 // main's own send, no access
	t := template.Must(template.New("x").Parse("{{with .}}x{{end}}"))
	_ = t
	go func() { _ = a.n; ch <- 2 }()
	// template consumes the first buffered message through reflect inside std
	tt := template.Must(template.New("y").Parse("{{range .}}{{.}}{{break}}{{end}}"))
	tt.Execute(io.Discard, ch)
	<-ch
	a = nil
	time.Sleep(10 * time.Millisecond)
}
