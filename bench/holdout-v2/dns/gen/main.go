// Command gen writes testdata/queries.bin: length-prefixed wire-format DNS
// queries from a fixed seed. Run from the module directory.
package main

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"

	"github.com/miekg/dns"
)

func main() {
	r := rand.New(rand.NewPCG(119, 1))
	labels := []string{"api", "www", "cdn", "mail", "static", "auth", "db", "edge", "img", "news", "shop", "git"}
	domains := []string{"example.com.", "example.net.", "corp.example.org.", "svc.cluster.local.", "eu-west-1.compute.example.com."}
	types := []uint16{dns.TypeA, dns.TypeA, dns.TypeA, dns.TypeA, dns.TypeAAAA, dns.TypeAAAA, dns.TypeMX, dns.TypeTXT}
	var out []byte
	for range 2048 {
		name := fmt.Sprintf("%s-%d.%s", labels[r.IntN(len(labels))], r.IntN(40), domains[r.IntN(len(domains))])
		m := new(dns.Msg)
		m.SetQuestion(name, types[r.IntN(len(types))])
		m.Id = uint16(r.Uint32())
		if r.IntN(4) != 0 {
			m.SetEdns0(4096, r.IntN(5) == 0)
		}
		b, err := m.Pack()
		if err != nil {
			panic(err)
		}
		out = binary.BigEndian.AppendUint16(out, uint16(len(b)))
		out = append(out, b...)
	}
	if err := os.WriteFile("testdata/queries.bin", out, 0o644); err != nil {
		panic(err)
	}
}
