// sx_rangecopy_retain: range over the array by value copies it first, so later
// iterations read headers that the body has already replaced.
package main

import "fmt"

type deck struct {
	cards [3][]byte
}

func (k *deck) Lay(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	k.cards[i] = d
}

func main() {
	k := &deck{}
	for i, s := range []string{"ace", "two", "six"} {
		k.Lay(i, []byte(s))
	}
	for i, card := range k.cards {
		if i == 0 {
			k.Lay(1, []byte("QQQ"))
			k.Lay(2, []byte("KKK"))
		}
		fmt.Print(string(card), " ")
	}
	fmt.Println(string(k.cards[1]), string(k.cards[2]))
}
