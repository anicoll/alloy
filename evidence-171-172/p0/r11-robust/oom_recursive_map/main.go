package main

type Tree map[string]Tree

func main() {
	n := 0
	for i := 0; i < 3; i++ {
		x := make([]Tree, i+1)
		x[0] = Tree{"a": nil}
		n += len(x[0])
	}
	println(n)
}
