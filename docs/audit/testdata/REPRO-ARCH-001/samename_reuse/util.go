package main

import ("fmt"; "sm/sub")

func Benign(n int) int {
	t := 0
	for i := 0; i < n; i++ {
		b := make([]byte, 4)
		b[0] = byte(i)
		t += int(b[0])
	}
	return t
}

func main() {
	fmt.Println(Benign(3), sub.Run(3))
}
