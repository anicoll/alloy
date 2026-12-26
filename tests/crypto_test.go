package tests

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"hash"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The digests and tags of random data of many lengths are those Go computes.
func TestHashesAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
)

func digest[H hmac.Hash](h own H, data []byte, cut int) string {
	d := h
	_ = d.Write(data[:cut])
	_ = d.Write(data[cut:])
	return hex.EncodeToString(d.Sum([]byte{}))
}

func tag[H hmac.Hash](h own H, key []byte, data []byte) string {
	m := hmac.New(h, key)
	_ = m.Write(data)
	return hex.EncodeToString(m.Sum([]byte{}))
}

func main() Result[void] {
	all := os.ReadFile(os.Args[1])?
	for _, word := range os.Args[2:] {
		n := strconv.Atoi(word)?
		data := all[:n]
		key := all[len(all)-n%300:]
		fmt.Println(digest(sha512.New(), data, n/3))
		fmt.Println(digest(sha512.New384(), data, n/3))
		fmt.Println(tag(sha512.New(), key, data))
		fmt.Println(tag(sha512.New384(), key, data))
		fmt.Println(tag(sha256.New(), key, data))
		fmt.Println(tag(sha1.New(), key, data))
		fmt.Println(tag(md5.New(), key, data))
	}
	return Ok()
}
`)
	data := make([]byte, 70000)
	rand.New(rand.NewSource(1)).Read(data)
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{file}
	var want strings.Builder
	lengths := []int{1000, 4095, 4096, 65535, 65536, 69000}
	for n := 0; n <= 300; n++ {
		lengths = append(lengths, n)
	}
	for _, n := range lengths {
		args = append(args, fmt.Sprint(n))
		msg, key := data[:n], data[len(data)-n%300:]
		fmt.Fprintf(&want, "%x\n%x\n", sha512.Sum512(msg), sha512.Sum384(msg))
		for _, h := range []func() hash.Hash{sha512.New, sha512.New384, sha256.New, sha1.New, md5.New} {
			m := hmac.New(h, key)
			m.Write(msg)
			fmt.Fprintf(&want, "%x\n", m.Sum(nil))
		}
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(want.String(), "\n")
	if len(got) != len(exp) {
		t.Fatalf("%d lines, want %d", len(got), len(exp))
	}
	for i := range got {
		if got[i] != exp[i] {
			t.Fatalf("length %d, line %d: %s, want %s", lengths[i/7], i%7, got[i], exp[i])
		}
	}
}
