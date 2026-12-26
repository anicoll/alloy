package tests

import (
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hash/crc32 against Go's, for every length to 1000 at 16 alignments and for
// data given in pieces, with the processor's instructions and without.
func TestCRC32AgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"hash/crc32"
	"os"
)

func main() Result[void] {
	data := os.ReadFile(os.Args[1])?
	for at := 0; at < 16; at++ {
		for n := 0; n <= 1000; n++ {
			fmt.Println(crc32.ChecksumIEEE(data[at:at + n]))
		}
	}
	for piece := 1; piece <= 300; piece++ {
		c := uint32(0)
		for at := 0; at < len(data); at += piece {
			c = crc32.Update(c, data[at:min(at + piece, len(data))])
		}
		fmt.Println(c)
	}
	fmt.Println(crc32.ChecksumIEEE(data), crc32.Update(uint32(0x12345678), data))
	return Ok()
}
`)
	data := make([]byte, 100003)
	x := uint32(1)
	for i := range data {
		x = x*1103515245 + 12345
		data[i] = byte(x >> 16)
	}
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for at := range 16 {
		for n := range 1001 {
			fmt.Fprintln(&want, crc32.ChecksumIEEE(data[at:at+n]))
		}
	}
	for range 300 {
		fmt.Fprintln(&want, crc32.ChecksumIEEE(data))
	}
	fmt.Fprintln(&want, crc32.ChecksumIEEE(data), crc32.Update(0x12345678, crc32.IEEETable, data))
	for _, how := range []string{"", "table"} {
		t.Setenv("ALLOY_CRC32", how)
		out, errs, code := command(".", "", 2*time.Minute, bin, file)
		if code != 0 || out != want.String() {
			got, exp := strings.Split(out, "\n"), strings.Split(want.String(), "\n")
			i := 0
			for i < len(got)-1 && got[i] == exp[i] {
				i++
			}
			t.Errorf("ALLOY_CRC32=%q: code %d, line %d is %q, want %q\n%s", how, code, i, got[i], exp[i], errs)
		}
	}
}
