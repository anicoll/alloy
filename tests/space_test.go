package tests

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
)

// strings.Fields and TrimSpace, and those of bytes, against Go's over random
// text: all the white space, what is next to it, and invalid UTF-8.
func TestWhiteSpaceAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

func main() Result[void] {
	data := os.ReadFile(os.Args[1])?
	for _, line := range bytes.Split(data, []byte{0}) {
		s := string(line)
		lent := strings.Fields(s)
		kept := strings.Fields(s)
		kept.append("")
		for _, f := range lent {
			fmt.Print([]byte(f))
		}
		fmt.Print(";")
		for _, f := range kept {
			fmt.Print([]byte(f))
		}
		fmt.Print(";", []byte(strings.TrimSpace(s)), bytes.Fields(line), bytes.TrimSpace(line))
		fmt.Println()
	}
	return Ok()
}
`)
	pieces := []string{"a", "bc", "defghijk", "lmnopqrstuvwxyz01", " ", "  ", "\t", "\n", "\v\f\r", "\x01", "\x1f", "!",
		"\x7f", "é", "Ж", "€", "😀", "\x80", "\x85", "\xa0", "\xc2", "\xe1", "\xe1\x9a", "\xe2", "\xe2\x80", "\xe3\x80", "\xf0\x80", "\xff", "\ufffd"}
	for r := rune(0x80); r <= 0x3001; r++ {
		if unicode.IsSpace(r) {
			// The space, its neighbours, and it cut short.
			pieces = append(pieces, string(r), string(r), string(r), string(r-1), string(r+1), string(r)[:len(string(r))-1])
		}
	}
	rng := rand.New(rand.NewSource(1))
	var data, want bytes.Buffer
	for i := range 30000 {
		var b strings.Builder
		for range rng.Intn(14) {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		s := b.String()
		if i > 0 {
			data.WriteByte(0)
		}
		data.WriteString(s)
		var fields strings.Builder
		for _, f := range strings.Fields(s) {
			fmt.Fprint(&fields, []byte(f))
		}
		fmt.Fprint(&want, fields.String(), ";", fields.String(), "[];", []byte(strings.TrimSpace(s)), bytes.Fields([]byte(s)), bytes.TrimSpace([]byte(s)), "\n")
	}
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, code := command(".", "", 2*time.Minute, bin, file)
	if code != 0 || out != want.String() {
		got, exp := strings.Split(out, "\n"), strings.Split(want.String(), "\n")
		i := 0
		for i < len(got)-1 && got[i] == exp[i] {
			i++
		}
		t.Errorf("code %d, line %d is %q, want %q\n%s", code, i, got[i], exp[i], errs)
	}
}
