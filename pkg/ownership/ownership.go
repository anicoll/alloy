// Package ownership measures, by walking a populated value with reflection,
// how much allocated storage each destination field holds (issue #77).
//
// It is the dynamic half of allocation provenance: an allocation profile says
// which helper allocated how many bytes, this walk says which field of the
// final object graph now owns storage, and how much. The difference between
// the two is storage that was allocated and replaced or discarded on the
// way (reflection-driven slice growth, decoder temporaries).
//
// Storage reachable twice (two fields sharing one backing array, two strings
// sharing bytes, a pointer reachable by several paths) is counted once, at
// the first path in a deterministic walk, and flagged Shared elsewhere.
package ownership

import (
	"fmt"
	"reflect"
	"sort"
	"unsafe"
)

// Node is one field (or element, map key or map value) of the walked value.
type Node struct {
	// Path names the destination: "Post.Comments[].Author". Elements merge
	// under "[]", map values under "[value]" and keys under "[key]".
	Path string `json:"path"`
	Kind string `json:"kind"`
	// Bytes is the storage this node's own allocation holds: a slice's
	// backing array (capacity times element size), a string's bytes, a map's
	// estimated storage, a pointer's target. Zero when the storage was
	// already counted elsewhere (Shared), is a constant string, or the node
	// owns none.
	Bytes int64 `json:"bytes"`
	// Allocations is the number of distinct allocations counted.
	Allocations int64 `json:"allocations"`
	// Estimated is set when Bytes is an estimate (maps).
	Estimated bool `json:"estimated,omitempty"`
	// SharedBytes is storage reachable here that was counted at another path.
	SharedBytes int64 `json:"shared_bytes,omitempty"`
	// Opaque is set where the walk cannot see inside (channels, funcs,
	// unsafe pointers): storage behind them is not counted.
	Opaque   bool    `json:"opaque,omitempty"`
	Children []*Node `json:"children,omitempty"`
}

// Tree is the result of a walk.
type Tree struct {
	Root       *Node `json:"root"`
	TotalBytes int64 `json:"total_bytes"`
	TotalAlloc int64 `json:"total_allocations"`
}

// Measure walks v. A pointer is followed to its target, which is counted.
func Measure(v any) *Tree {
	w := &walker{seen: map[uintptr]bool{}, nodes: map[string]*Node{}, depth: 0}
	rv := reflect.ValueOf(v)
	name := "value"
	if rv.IsValid() {
		t := rv.Type()
		for n := 0; t.Kind() == reflect.Pointer && n < maxDepth; n++ { // type P *P has no end
			t = t.Elem()
		}
		if t.Name() != "" {
			name = t.Name()
		}
	}
	// The root pointer is the caller's own variable, not storage the walk
	// attributes: only what it points at is walked.
	for n := 0; n < maxDepth && rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) && !rv.IsNil(); n++ {
		rv = rv.Elem()
	}
	root := w.node(name, "")
	w.visit(root, rv)
	w.finish()
	t := &Tree{Root: root}
	var sum func(n *Node)
	sum = func(n *Node) {
		t.TotalBytes += n.Bytes
		t.TotalAlloc += n.Allocations
		for _, c := range n.Children {
			sum(c)
		}
	}
	sum(root)
	return t
}

// Flat returns the nodes with their paths, depth first.
func (t *Tree) Flat() []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		out = append(out, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(t.Root)
	return out
}

// Find returns the node for path, or nil.
func (t *Tree) Find(path string) *Node {
	for _, n := range t.Flat() {
		if n.Path == path {
			return n
		}
	}
	return nil
}

type walker struct {
	seen  map[uintptr]bool
	nodes map[string]*Node
	order []*Node
	depth int
}

func (w *walker) node(path, kind string) *Node {
	if n, ok := w.nodes[path]; ok {
		return n
	}
	n := &Node{Path: path, Kind: kind}
	w.nodes[path] = n
	w.order = append(w.order, n)
	return n
}

func (w *walker) finish() {
	// Children are listed in discovery order under their parent path.
	for _, n := range w.order {
		parent := parentPath(n.Path)
		if p, ok := w.nodes[parent]; ok && p != n {
			p.Children = append(p.Children, n)
		}
	}
}

func parentPath(p string) string {
	depth := 0
	for i := len(p) - 1; i >= 0; i-- {
		switch p[i] {
		case ']':
			depth++
		case '[':
			depth--
			if depth == 0 {
				return p[:i]
			}
		case '.':
			if depth == 0 {
				return p[:i]
			}
		}
	}
	return ""
}

// claim records an allocation at ptr of size bytes for n, once.
func (w *walker) claim(n *Node, ptr uintptr, size int64) bool {
	if ptr == 0 || size == 0 {
		return false
	}
	if w.seen[ptr] {
		n.SharedBytes += size
		return false
	}
	w.seen[ptr] = true
	n.Bytes += size
	n.Allocations++
	return true
}

// first reports whether ptr has not been reached before, recording it.
func (w *walker) first(ptr uintptr) bool {
	if ptr == 0 || w.seen[ptr] {
		return false
	}
	w.seen[ptr] = true
	return true
}

const maxDepth = 64

func (w *walker) visit(n *Node, v reflect.Value) {
	if !v.IsValid() {
		return
	}
	w.depth++
	defer func() { w.depth-- }()
	if w.depth > maxDepth {
		n.Opaque = true
		return
	}
	t := v.Type()
	if n.Kind == "" {
		n.Kind = kindOf(t)
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		el := v.Elem()
		if w.claim(n, v.Pointer(), int64(el.Type().Size())) {
			// What the target holds is attributed to the target's own
			// node, so a pointer's bytes are the target object alone.
			w.visit(w.node(n.Path+"*", kindOf(el.Type())), el)
		}
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		w.visit(n, v.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			c := w.node(n.Path+"."+f.Name, kindOf(f.Type))
			w.visit(c, v.Field(i))
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		elemSize := int64(t.Elem().Size())
		if w.claim(n, v.Pointer(), int64(v.Cap())*elemSize) {
			ec := w.node(n.Path+"[]", kindOf(t.Elem()))
			for i := 0; i < v.Len(); i++ {
				w.visit(ec, v.Index(i))
			}
		}
		// A shared backing array's elements are counted where it was
		// first reached.
	case reflect.Array:
		ec := w.node(n.Path+"[]", kindOf(t.Elem()))
		for i := 0; i < v.Len(); i++ {
			w.visit(ec, v.Index(i))
		}
	case reflect.String:
		if v.Len() == 0 {
			return
		}
		w.claim(n, uintptr(unsafe.Pointer(unsafe.StringData(v.String()))), int64(v.Len()))
	case reflect.Map:
		if v.IsNil() {
			return
		}
		if w.first(v.Pointer()) {
			n.Estimated = true
			// Storage estimate: entries times key and value size, plus one
			// pointer-sized control word per entry.
			per := int64(t.Key().Size()+t.Elem().Size()) + 8
			n.Bytes += int64(v.Len()) * per
			n.Allocations++
			kc := w.node(n.Path+"[key]", kindOf(t.Key()))
			vc := w.node(n.Path+"[value]", kindOf(t.Elem()))
			iter := v.MapRange()
			var keys []reflect.Value
			var vals []reflect.Value
			for iter.Next() {
				keys = append(keys, iter.Key())
				vals = append(vals, iter.Value())
			}
			// A deterministic walk: order by formatted key.
			idx := make([]int, len(keys))
			for i := range idx {
				idx[i] = i
			}
			sort.Slice(idx, func(a, b int) bool { return fmt.Sprint(keys[idx[a]]) < fmt.Sprint(keys[idx[b]]) })
			for _, i := range idx {
				w.visit(kc, keys[i])
				w.visit(vc, vals[i])
			}
		}
	case reflect.Chan, reflect.Func, reflect.UnsafePointer:
		if !v.IsNil() {
			n.Opaque = true
		}
	}
}

func kindOf(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Slice:
		return "slice"
	case reflect.Array:
		return "array"
	case reflect.Map:
		return "map"
	case reflect.Pointer:
		return "pointer"
	case reflect.Interface:
		return "interface"
	case reflect.Struct:
		return "struct"
	case reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return "opaque"
	}
	return "scalar"
}
