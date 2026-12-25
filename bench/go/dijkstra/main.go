package main

import "fmt"

type edge struct{ to, cost int }
type item struct{ dist, node int }
type heap struct{ items []item }

func (h *heap) push(x item) {
	h.items = append(h.items, x)
	for i := len(h.items) - 1; i > 0; {
		up := (i - 1) / 2
		if h.items[up].dist <= h.items[i].dist {
			break
		}
		h.items[up], h.items[i] = h.items[i], h.items[up]
		i = up
	}
}

func (h *heap) pop() (item, bool) {
	n := len(h.items)
	if n == 0 {
		return item{}, false
	}
	top := h.items[0]
	last := h.items[n-1]
	h.items = h.items[:n-1]
	if n == 1 {
		return top, true
	}
	h.items[0] = last
	for i := 0; ; {
		kid := 2*i + 1
		if kid >= len(h.items) {
			break
		}
		if kid+1 < len(h.items) && h.items[kid+1].dist < h.items[kid].dist {
			kid++
		}
		if h.items[i].dist <= h.items[kid].dist {
			break
		}
		h.items[i], h.items[kid] = h.items[kid], h.items[i]
		i = kid
	}
	return top, true
}

func shortest(graph [][]edge, from int) []int {
	dist := make([]int, len(graph))
	for i := range dist {
		dist[i] = 1 << 60
	}
	dist[from] = 0
	h := heap{}
	h.push(item{0, from})
	for {
		it, ok := h.pop()
		if !ok {
			return dist
		}
		if it.dist > dist[it.node] {
			continue
		}
		for _, e := range graph[it.node] {
			if d := it.dist + e.cost; d < dist[e.to] {
				dist[e.to] = d
				h.push(item{d, e.to})
			}
		}
	}
}

func main() {
	n := 50000
	graph := make([][]edge, n)
	x := 1
	for i := 0; i < n*5; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		a := x >> 8
		x = (x*1103515245 + 12345) % 2147483648
		b := x >> 8
		graph[a%n] = append(graph[a%n], edge{b % n, 1 + a%97})
	}
	sum := 0
	for s := 0; s < 10; s++ {
		for _, d := range shortest(graph, s*37) {
			if d < 1<<60 {
				sum += d
			}
		}
	}
	fmt.Println(sum)
}
