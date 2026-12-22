package main

import "fmt"

var g [4][]byte

func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }

type T struct{ a [4][]byte }

func mk(b []byte) T { var t T; t.a[0] = b; return t }
func main()         { b := []byte("aaaa"); g = mk(b).a; gput(0, []byte("bbbb")); fmt.Println(string(b)) }
