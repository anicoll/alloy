// lx_g_jsonnull_retain: encoding/json writes null for a nil slice and an empty
// string for an empty one.
package main

import (
	"encoding/json"
	"fmt"
)

type doc struct {
	Body []byte
}

func main() {
	rows := []string{"hi", "", "yo"}
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		out, err := json.Marshal(doc{buf})
		fmt.Println(string(out), err)
	}
}
