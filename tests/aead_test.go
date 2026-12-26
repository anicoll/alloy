package tests

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Go's AES-256-GCM opens what crypto/aead seals, and the other way round.
func TestAEADAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"crypto/aead"
	"encoding/hex"
	"os"
	"strconv"
)

// Arguments: a directory and the number of cases. Case i has a key, additional
// data, a message and what Go sealed, in files.
func main() Result[void] {
	dir := os.Args[1]
	for i := range strconv.Atoi(os.Args[2])? {
		base := dir + "/" + strconv.Itoa(i)
		key := aead.KeyFrom(hex.DecodeString(os.ReadTextFile(base + ".key")?)?)?
		ad := os.ReadFile(base + ".ad")?
		message := os.ReadFile(base + ".msg")?
		os.WriteFile(base + ".sealed", key.Seal(message, ad)?)?
		os.WriteFile(base + ".opened", key.Open(os.ReadFile(base + ".go")?, ad)?)?
	}
	return Ok()
}
`)
	dir := t.TempDir()
	r := rand.New(rand.NewSource(3))
	random := func(n int) []byte {
		b := make([]byte, n)
		r.Read(b)
		return b
	}
	sizes := []int{0, 1, 15, 16, 17, 31, 32, 33, 1000, 16384, 100000, 3 << 20}
	type one struct{ key, ad, msg []byte }
	var cases []one
	var gcms []cipher.AEAD
	for i := range 60 {
		n := r.Intn(500)
		if i < len(sizes) {
			n = sizes[i]
		}
		c := one{random(32), random(r.Intn(3) * r.Intn(100)), random(n)}
		block, err := aes.NewCipher(c.key)
		if err != nil {
			t.Fatal(err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
		nonce := random(12)
		base := filepath.Join(dir, fmt.Sprint(i))
		for suffix, data := range map[string][]byte{".key": []byte(hex.EncodeToString(c.key)), ".ad": c.ad, ".msg": c.msg, ".go": gcm.Seal(nonce, nonce, c.msg, c.ad)} {
			if err := os.WriteFile(base+suffix, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cases, gcms = append(cases, c), append(gcms, gcm)
	}
	if out, err := exec.Command(bin, dir, fmt.Sprint(len(cases))).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nonces := map[string]bool{}
	for i, c := range cases {
		base := filepath.Join(dir, fmt.Sprint(i))
		opened, err := os.ReadFile(base + ".opened")
		if err != nil || !bytes.Equal(opened, c.msg) {
			t.Errorf("case %d: Open of Go's message: %v", i, err)
		}
		sealed, err := os.ReadFile(base + ".sealed")
		if err != nil || len(sealed) != len(c.msg)+28 {
			t.Fatalf("case %d: sealed %d bytes, %v", i, len(sealed), err)
		}
		nonces[string(sealed[:12])] = true
		plain, err := gcms[i].Open(nil, sealed[:12], sealed[12:], c.ad)
		if err != nil || !bytes.Equal(plain, c.msg) {
			t.Errorf("case %d: Go can't open it: %v", i, err)
		}
	}
	if len(nonces) != len(cases) {
		t.Errorf("%d different nonces in %d messages", len(nonces), len(cases))
	}
}
