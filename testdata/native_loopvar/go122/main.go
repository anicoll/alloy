package main

func main() {
	done := make(chan int, 1)
	done <- 3
	var fs []func()
	for i := 0; i < <-done; i++ {
		done <- 3
		fs = append(fs, func() { print(i, " ") })
	}
	for n := range 3 {
		fs[n]()
	}
	println("end")
}
