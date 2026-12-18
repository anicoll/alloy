// Command demo is the worked example set for golife. Each helper is a
// small, runnable-under-stock-Go pattern; `golife analyse ./cmd/demo`
// reports a release candidate for every pattern except the last one,
// which deliberately escapes to a global and must stay unknown.
//
// Patterns, in order:
//
//  1. canonical: build -> launch -> go consume (scalar load, scalar send)
//  2. sequential local allocation read twice before return
//  3. multi-load consume (two scalar loads, release after the second)
//  4. spawned closure capturing the slice header
//  5. generic build/consume instantiated at []byte
//  6. generic pass-through identity between build and consume
//  7. tuple return (slice is result 0, extracted in the caller)
//  8. method spawn (receiver value, slice argument, scalar output)
//  9. WaitGroup joined borrowing (child reads, Done, parent reads after Wait)
//
// 10. unbuffered channel transfer (producer sends slice, receiver reads)
// 11. escaping store to a global (the deliberate unknown)
package main

import (
	"fmt"
	"sync"
)

// --- 1. canonical transfer -------------------------------------------------

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func launch(n int, out chan<- byte) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

// --- 2. sequential local ---------------------------------------------------

func localSum() byte {
	b := make([]byte, 2)
	b[0] = 1
	b[1] = 2
	return b[0] + b[1]
}

// --- 3. multi-load consume -------------------------------------------------

func sumConsume(p []byte, out chan<- byte) {
	out <- p[0] + p[1]
}

// --- 4. spawned closure ----------------------------------------------------

func launchClosure(n int, out chan<- byte) {
	b := build(n)
	go func() {
		out <- b[0]
	}()
}

// --- 5. generics -----------------------------------------------------------

func buildG[T any](n int, v T) []T {
	b := make([]T, n)
	b[0] = v
	return b
}

func consumeG[T any](p []T, out chan<- T) {
	v := p[0]
	out <- v
}

func launchG(out chan<- byte) {
	b := buildG[byte](4, 11)
	go consumeG[byte](b, out)
}

// --- 6. generic pass-through ----------------------------------------------

func pass[T any](x T) T { return x }

func launchIdentity(out chan<- byte) {
	b := pass(build(4))
	go consume(b, out)
}

// --- 7. tuple return -------------------------------------------------------

func pair(n int) ([]byte, int) {
	b := make([]byte, n)
	b[0] = 13
	return b, n
}

func launchPair(out chan<- byte) {
	b, _ := pair(4)
	go consume(b, out)
}

// --- 8. method spawn -------------------------------------------------------

type worker struct{}

func (worker) run(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func launchMethod(out chan<- byte) {
	b := build(4)
	var w worker
	go w.run(b, out)
}

// --- 9. WaitGroup joined borrowing ----------------------------------------

func borrowReader(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	if v == 99 {
		println(v)
	}
	wg.Done()
}

func launchJoined(out chan<- byte) {
	b := build(4)
	var wg sync.WaitGroup
	wg.Add(1)
	go borrowReader(b, &wg)
	wg.Wait()
	out <- b[0]
}

// --- 10. unbuffered channel transfer --------------------------------------

func produce(out chan<- []byte) {
	out <- build(4)
}

func channelPattern() byte {
	ch := make(chan []byte)
	go produce(ch)
	p := <-ch
	return p[0]
}

// --- 11. deliberate escape (must remain unknown) --------------------------

var escapedSink []byte

func launchEscaped() {
	b := make([]byte, 1)
	b[0] = 17
	escapedSink = b // published to a global: lifetime unbounded here
}

// --- driver ----------------------------------------------------------------

func recv1(fn func(chan<- byte)) byte {
	out := make(chan byte, 1) // buffered: launchJoined sends from the calling goroutine
	fn(out)
	return <-out
}

func main() {
	fmt.Println("canonical:   ", recv1(func(out chan<- byte) { launch(4, out) }))
	fmt.Println("local:       ", localSum())
	fmt.Println("multi-load:  ", recv1(func(out chan<- byte) {
		b := build(4)
		b[1] = 5
		go sumConsume(b, out)
	}))
	fmt.Println("closure:     ", recv1(func(out chan<- byte) { launchClosure(4, out) }))
	fmt.Println("generics:    ", recv1(launchG))
	fmt.Println("pass-through:", recv1(launchIdentity))
	fmt.Println("tuple:       ", recv1(launchPair))
	fmt.Println("method:      ", recv1(launchMethod))
	fmt.Println("joined:      ", recv1(launchJoined))
	fmt.Println("channel:     ", channelPattern())
	launchEscaped()
	fmt.Println("escaped:     ", escapedSink[0], "(global; golife must say unknown)")
}
