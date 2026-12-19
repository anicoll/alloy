package main

import "fmt"

type Comment struct {
	Author string
	Text   string
}

type Document struct {
	Title    string
	Raw      []byte
	Comments []*Comment
}

// parse returns an aggregate: the document, the comments backing array and
// each comment form one ownership cohort rooted at doc. Raw borrows data.
func parse(data []byte) *Document {
	doc := &Document{Title: string(data[:1]), Raw: data}
	for i := 0; i < len(data); i++ {
		doc.Comments = append(doc.Comments, &Comment{Author: "a", Text: "t"})
	}
	return doc
}

func validate(d *Document) int { return len(d.Comments) + len(d.Raw) }

func render(d *Document) string { return d.Title + fmt.Sprint(len(d.Comments)) }

// process: the document region is function-local; its release is the last
// use of the root.
func process(data []byte) int {
	doc := parse(data)
	n := validate(doc)
	return n + len(render(doc))
}

// perIteration: one document region per loop iteration, confined to it.
func perIteration(inputs [][]byte) int {
	total := 0
	for _, in := range inputs {
		d := parse(in)
		total += validate(d)
	}
	return total
}

// build: a returned aggregate. Its lifetime is decided by callers.
type Tree struct{ Left, Right *Node }
type Node struct{ V int }

func build() *Tree {
	root := &Tree{}
	root.Left = &Node{V: 1}
	root.Right = &Node{V: 2}
	return root
}

func sum(t *Tree) int { return t.Left.V + t.Right.V }

func useTree() int {
	t := build()
	return sum(t)
}

// local: function-local regions without a producer call.
func local() int {
	a := &Node{V: 1}
	t := &Tree{Left: a}
	t.Right = &Node{V: 2}
	return sum(t)
}

// carried: the aggregate survives into the next iteration.
func carried(inputs [][]byte) int {
	var prev *Document
	total := 0
	for _, in := range inputs {
		d := parse(in)
		if prev != nil {
			total += validate(prev)
		}
		prev = d
	}
	return total
}

func main() {
	fmt.Println(process([]byte("abc")), perIteration([][]byte{[]byte("ab")}), useTree(), local(), carried([][]byte{[]byte("a"), []byte("b")}))
}
