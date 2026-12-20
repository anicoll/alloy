package main

var sink *int

func main() {
	a := make([]byte, 4); p := new(int)
	a[0] = 1
	*p = int(a[0])
	println(*p)
}
