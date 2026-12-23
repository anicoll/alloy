package main

type Page[T any] struct {
	Items []T
	Next  *Page[T]
}

func each[T any](p *Page[T], f func(*Page[T])) {
	if p == nil {
		return
	}
	f(p)
	each(p.Next, f)
}

func main() {
	p := &Page[struct {
		ID int `json:"id" doc:"id: the key"`
	}]{}
	n := 0
	each(p, func(*Page[struct {
		ID int `json:"id" doc:"id: the key"`
	}]) { n++ })
	println(n)
}
