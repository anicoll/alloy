package main

func main() {
	switch b := 1; b {
	case 1:
		b := make([]byte, 4)
		c := b
		b = nil
		use(c)
	}
}
