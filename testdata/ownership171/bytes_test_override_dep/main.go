package main

import (
	"fmt"

	"example.com/bytestestoverridedep/p"
	"example.com/bytestestoverridedep/q"
)

func main() { fmt.Println(q.Run(&q.Named{Meter: &p.Meter{}}, []int{8, 5, 8})) }
