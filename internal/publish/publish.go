// Package publish writes JSON reports with source paths made relative to
// the analysed module, so that two checkouts of one module give the same
// bytes (#121, B20). Analysis keeps absolute paths; only output changes.
//
// A path is rewritten only where it is recognisably one: the module root at
// the start of a token, followed by a Go file name. The same characters in a
// package path, in another directory's path or in source text are left alone.
package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// goFile matches what must follow the root: the rest of a Go file name, at
// the end of the string or before a position or punctuation.
var goFile = regexp.MustCompile(`^[^ :"\n]*\.go($|[:,) ])`)

// verbatim names the fields that hold source text or a program's own output,
// which must stay byte for byte: a rewritten diff no longer applies.
var verbatim = map[string]bool{"diff": true, "output": true}

// Relative makes the paths under root that s names module-relative,
// including paths embedded in IDs and messages. A consumer that joins on
// published strings applies it to both sides.
func Relative(s, root string) string {
	if root == "" || filepath.Dir(root) == root {
		return s
	}
	for _, dir := range []string{root + string(filepath.Separator), filepath.ToSlash(root) + "/"} {
		var out strings.Builder
		done := 0
		for from := 0; ; {
			i := strings.Index(s[from:], dir)
			if i < 0 {
				break
			}
			i += from
			from = i + len(dir)
			// Messages and IDs put a path first, after "@" or after a space.
			if (i == 0 || s[i-1] == '@' || s[i-1] == ' ') && goFile.MatchString(s[from:]) {
				out.WriteString(s[done:i])
				done = from
			}
		}
		if done > 0 {
			out.WriteString(s[done:])
			s = out.String()
		}
	}
	return s
}

// JSON writes v as indented JSON with the paths in its string values
// relative to root. The keep values are whole strings left as they are:
// files the caller is meant to open from any directory.
func JSON(w io.Writer, v any, root string, keep ...string) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	data := buf.Bytes()
	var out bytes.Buffer
	done, key := 0, ""
	// Outside a string literal encoded JSON has no quote, so each quote
	// found here opens a key or a string value.
	for i := 0; i < len(data); i++ {
		if data[i] != '"' {
			continue
		}
		end := i + 1
		for data[end] != '"' {
			if data[end] == '\\' {
				end++
			}
			end++
		}
		end++
		isKey := end < len(data) && data[end] == ':'
		var s string
		if isKey || !verbatim[key] {
			if err := json.Unmarshal(data[i:end], &s); err != nil {
				return fmt.Errorf("publish: %w", err)
			}
		}
		switch {
		case isKey:
			key = s
		case !verbatim[key] && !kept[s]:
			if r := Relative(s, root); r != s {
				quoted, err := json.Marshal(r)
				if err != nil {
					return fmt.Errorf("publish: %w", err)
				}
				out.Write(data[done:i])
				out.Write(quoted)
				done = end
			}
		}
		i = end - 1
	}
	out.Write(data[done:])
	_, err := w.Write(out.Bytes())
	return err
}
