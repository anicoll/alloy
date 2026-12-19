package main

import (
	"fmt"
	"sync"
)

type Comment struct{ Text string }
type Doc struct{ Comments []*Comment }

var saved *Comment
var savedSlice []*Comment
var registry = map[string]*Comment{}

type Iface interface{ Handle(*Comment) }

func mk() *Doc {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"}, &Comment{Text: "y"})
	return d
}

func read(c *Comment) int { return len(c.Text) }

// extractChild returns a child while the root dies.
func extractChild() *Comment {
	d := mk()
	return d.Comments[0]
}

// childToGlobal stores a child in a global.
func childToGlobal() {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	saved = d.Comments[0]
}

// childToMap stores a child in a map.
func childToMap() {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	registry["k"] = d.Comments[0]
}

// childToLocalMap shares a child between the document and a returned map.
func childToLocalMap() map[string]*Comment {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	m := map[string]*Comment{}
	m["k"] = d.Comments[0]
	return m
}

// childCaptured captures a child in a closure that escapes.
func childCaptured() func() int {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	c := d.Comments[0]
	return func() int { return len(c.Text) }
}

// interior returns an interior pointer.
func interior() *string {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	return &d.Comments[0].Text
}

// subslice returns a subslice of the children backing array.
func subslice() []*Comment {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"}, &Comment{Text: "y"})
	return d.Comments[1:]
}

// unjoined hands a child to a goroutine that is never joined.
func unjoined() {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	go func(c *Comment) { fmt.Println(c.Text) }(d.Comments[0])
}

// toInterface hands a child to an unknown interface implementation.
func toInterface(h Iface) {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	h.Handle(d.Comments[0])
}

// rootGlobal publishes the root itself: lifetime-safe, never reclaimed.
var roots []*Doc

func rootGlobal() {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	roots = append(roots, d)
}

// joined shares a document with two goroutines that are joined.
func joined() int {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	var wg sync.WaitGroup
	wg.Add(2)
	n := 0
	go func() { defer wg.Done(); n += read(d.Comments[0]) }()
	go func() { defer wg.Done(); _ = read(d.Comments[0]) }()
	wg.Wait()
	return n
}

// safe is the positive control: nothing leaves the function.
func safe() int {
	d := &Doc{}
	d.Comments = append(d.Comments, &Comment{Text: "x"})
	return read(d.Comments[0])
}

func main() {
	_ = extractChild()
	childToGlobal()
	childToMap()
	_ = childToLocalMap()
	_ = childCaptured()
	_ = interior()
	_ = subslice()
	unjoined()
	rootGlobal()
	fmt.Println(joined(), safe(), saved, savedSlice, len(registry), len(roots))
}
