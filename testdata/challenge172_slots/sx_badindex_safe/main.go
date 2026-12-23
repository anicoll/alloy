// sx_badindex_safe: the put with a bad index panics after its make and leaves
// the other slots as they were.
package main

import "fmt"

type mem struct {
	page [2][]byte
}

func (m *mem) Store(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	m.page[i] = d
}

func (m *mem) Try(i int, s string) (err any) {
	defer func() { err = recover() }()
	m.Store(i, []byte(s))
	return nil
}

func main() {
	m := &mem{}
	fmt.Println(m.Try(1, "good"))
	fmt.Println(m.Try(2, "evil"))
	fmt.Println(string(m.page[1]), m.page[0] == nil)
	fmt.Println(m.Try(1, "best"))
	fmt.Println(string(m.page[1]))
}
