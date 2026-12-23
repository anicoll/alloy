// sx_sortslice_retain: the comparison function called by sort.Slice puts; key
// was read before the sort and is used after it.
package main

import (
	"fmt"
	"sort"
)

type index struct {
	keys [2][]byte
}

func (x *index) setKey(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	x.keys[i] = d
}

func main() {
	x := &index{}
	x.setKey(0, []byte("pivot"))
	key := x.keys[0]
	nums := []int{5, 3, 9, 1}
	sort.Slice(nums, func(i, j int) bool {
		x.setKey(0, []byte("least"))
		return nums[i] < nums[j]
	})
	fmt.Println(nums, string(key), string(x.keys[0]))
}
