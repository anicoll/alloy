package main

import (
	"io"
	"text/template"
	"time"
)

// text/template ranges over the channel (std code, unstamped receives).
// Control: b is ordered through fin. (violating variant: the instrumented receive on the closed channel is paired with the stale
// stamp of G1's send, so the tracker believes main is ordered after G1's
// access to b. Really main only synchronised with G2's close.
func main() {
	b := make([]byte, 64)
	kb := b
	ch := make(chan int, 2)
	fin := make(chan int, 1)
	go func() {
		_ = kb[0]
		fin <- 1
		ch <- 1
	}()
	go func() {
		time.Sleep(50 * time.Millisecond)
		ch <- 2
		close(ch)
	}()
	tmpl := template.Must(template.New("t").Parse("{{range .}}{{.}}{{end}}"))
	go func() { tmpl.Execute(io.Discard, ch) }()
	time.Sleep(200 * time.Millisecond)
	<-ch
	<-fin
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
