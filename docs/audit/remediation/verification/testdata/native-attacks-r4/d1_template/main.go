package main

import (
	"io"
	"text/template"
	"time"
)

type T struct{ n int }

func main() {
	a := &T{1}
	done := make(chan int, 1)
	ch := make(chan int, 1)
	go func() { _ = a.n; done <- 1; ch <- 5; close(ch) }()
	t := template.Must(template.New("x").Parse("{{range .}}{{.}}{{end}}"))
	t.Execute(io.Discard, ch)
	a = nil
	time.Sleep(10 * time.Millisecond)
	_ = done
}
