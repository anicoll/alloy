// sx_recovered_retain: the callee puts and then panics; the deferred function
// reads the value captured before the call.
package main

import "fmt"

type tx struct {
	cell [2][]byte
}

func (t *tx) Write(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	t.cell[i] = d
}

func (t *tx) commit() {
	t.Write(0, []byte("dirty"))
	panic("disk full")
}

func (t *tx) run() (msg string) {
	saved := t.cell[0]
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r, ": was ", string(saved))
		}
	}()
	t.commit()
	return "done"
}

func main() {
	t := &tx{}
	t.Write(0, []byte("clean"))
	fmt.Println(t.run())
}
