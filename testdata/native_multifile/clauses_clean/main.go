package main

// The type and the helper are in shapes.go. size is a field key
// here and a variable name in both files.
func main() {
	for i := range 3 {
		switch i {
		case 0:
			size := make([]byte, 4)
			sum(size)
		case 1:
			size := 2
			b := &box{size: size}
			b.size += size
		default:
			other := make([]byte, 4)
			sum(other[1:])
		}
	}
}
