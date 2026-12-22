// lx_r_delta_retain: the row before is read to compute the difference with the
// current one.
package main

import "fmt"

func main() {
	rows := []string{"aaaa", "abca", "bbca"}
	var prev []byte
	for _, r := range rows {
		diff := make([]byte, len(r))
		cur := make([]byte, len(r))
		copy(cur, r)
		for j := range cur {
			diff[j] = '0'
			if prev != nil {
				diff[j] += cur[j] - prev[j]
			}
		}
		fmt.Println(string(diff))
		prev = cur
	}
}
