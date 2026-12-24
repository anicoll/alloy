package main

// Every callee is in keep.go, and each clause reads its storage after its end
// or can leave early. All of it is correct Go.
func main() {
	for i := range 4 {
		switch i {
		case 0:
			stored := make([]byte, 4)
			store(stored)
		case 1:
			hidden := make([]byte, 4)
			clear(hidden)
		case 2:
			method := make([]byte, 4)
			(&keeper{}).take(method)
		default:
			exits := make([]byte, 4)
			quitIf(i > 5)
			exits[0] = 1
		}
	}
	println(kept[0], cleared[0], last.b[0])
}
