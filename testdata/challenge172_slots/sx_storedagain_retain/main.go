// sx_storedagain_retain: the new value is stored in the slot and, after that,
// also in a second array.
package main

import "fmt"

type journal struct {
	live [2][]byte
	kept [2][]byte
}

func (j *journal) Add(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	j.live[i] = d
	if j.kept[i] == nil {
		j.kept[i] = d
	}
}

func main() {
	j := &journal{}
	for _, s := range []string{"origin", "second", "third"} {
		j.Add(1, []byte(s))
	}
	fmt.Println(string(j.live[1]), string(j.kept[1]))
}
