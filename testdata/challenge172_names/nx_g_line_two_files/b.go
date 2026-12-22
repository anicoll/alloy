package main

import "fmt"

func past(rows []string) {
	for _, row := range rows {
//line grow.y:9:1
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf[:5]))
	}
}
