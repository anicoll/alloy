package main

import (
	"fmt"
	"reflect"
)

func main() {
	a := make([]byte, 8)
	fmt.Println(reflect.TypeOf(a), reflect.DeepEqual(a, a))
	a = nil
}
