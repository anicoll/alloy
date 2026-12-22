// cx_region_twocallers_retain: put is called with a harmless destination by near and with
// the long-lived cell here.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func put(d *[]byte, v []byte) { *d = v }

func near(v []byte) int {
	var tmp []byte
	put(&tmp, v)
	return tally(tmp)
}

func run(sizes []int) int {
	total := 0
	kept := new([]byte)
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		total += near(b)
		if i == 0 {
			put(kept, b)
		}
	}
	return total*100000 + tally(*kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
