package main
import "reflect"
func refSend(c chan int) { reflect.ValueOf(c).Send(reflect.ValueOf(1)) }
