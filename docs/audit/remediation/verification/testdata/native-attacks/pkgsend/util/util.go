package util

func Send(ch chan<- struct{}) { ch <- struct{}{} }
