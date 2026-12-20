package rh
import "reflect"
func Send(c chan int) { reflect.ValueOf(c).Send(reflect.ValueOf(1)) }
