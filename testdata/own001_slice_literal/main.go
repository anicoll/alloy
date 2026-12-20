package main

var sink int

func read(xs [][]byte) {
	for _, x := range xs {
		sink += int(x[0])
	}
}

func main() {
	read([][]byte{{1}, {2}, {3}})
	println(sink)
}
