package util

func Send(ch chan<- int) { ch <- 1 }
