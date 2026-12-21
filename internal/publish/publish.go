// Package publish writes JSON reports with source paths made relative to
// the analysed module, so that two checkouts of one module give the same
// bytes (#121, B20). Analysis keeps absolute paths; only output changes.
package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
)

// Relative removes the module root from every path in s, including paths
// embedded in IDs and messages. Paths outside root are unchanged. A
// consumer that joins on published strings applies it to both sides, which
// also accepts the absolute form.
func Relative(s, root string) string {
	return string(relative([]byte(s), root, func(p string) []byte { return []byte(p) }))
}

func relative(data []byte, root string, encode func(string) []byte) []byte {
	if root == "" || filepath.Dir(root) == root {
		return data
	}
	for _, dir := range []string{root + string(filepath.Separator), filepath.ToSlash(root) + "/"} {
		data = bytes.ReplaceAll(data, encode(dir), nil)
	}
	return data
}

// quoted is the JSON string literal of s, as the encoder writes it.
func quoted(s string) []byte {
	b, _ := json.Marshal(s) // a string cannot fail to marshal
	return b
}

// JSON writes v as indented JSON with paths relative to root. The keep
// values are whole string fields left as they are: files the caller may
// open from any directory, and paths echoed from flags.
func JSON(w io.Writer, v any, root string, keep ...string) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	data := buf.Bytes()
	// A NUL cannot occur raw in encoded JSON, so it marks a held value.
	held := func(i int) []byte { return []byte(fmt.Sprintf("\x00%d\x00", i)) }
	for i, k := range keep {
		if k != "" {
			data = bytes.ReplaceAll(data, quoted(k), held(i))
		}
	}
	data = relative(data, root, func(p string) []byte {
		q := quoted(p)
		return q[1 : len(q)-1]
	})
	for i, k := range keep {
		if k != "" {
			data = bytes.ReplaceAll(data, held(i), quoted(k))
		}
	}
	_, err := w.Write(data)
	return err
}
