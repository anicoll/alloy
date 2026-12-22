package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/miekg/dns"

	"holdoutv2/harness"
)

const batch = 32

var spec = harness.Spec{Name: "dns", Data: "testdata/queries.bin", Ops: 50000, Warmup: 1000, Load: load}

// server answers wire-format queries from an in-memory zone, as an
// authoritative server's request loop does.
type server struct {
	queries [][]byte
	zone    map[string][]dns.RR

	hand      bool
	req, resp dns.Msg
	out       []byte
}

func load(mode, data string) (harness.Workload, error) {
	raw, err := os.ReadFile(data)
	if err != nil {
		return nil, err
	}
	s := &server{zone: map[string][]dns.RR{}, hand: mode == "hand"}
	for len(raw) > 0 {
		if len(raw) < 2 || len(raw) < 2+int(binary.BigEndian.Uint16(raw)) {
			return nil, fmt.Errorf("truncated dataset")
		}
		n := int(binary.BigEndian.Uint16(raw))
		s.queries = append(s.queries, raw[2:2+n])
		raw = raw[2+n:]
	}
	if len(s.queries)%batch != 0 {
		return nil, fmt.Errorf("query count %d is not a multiple of %d", len(s.queries), batch)
	}
	for i, q := range s.queries {
		var m dns.Msg
		if err := m.Unpack(q); err != nil {
			return nil, err
		}
		name := strings.ToLower(m.Question[0].Name)
		if _, ok := s.zone[name]; !ok && i%11 != 0 { // the rest are NXDOMAIN
			s.zone[name] = records(m.Question[0].Name, i)
		}
	}
	if s.hand {
		s.out = make([]byte, 4096)
	}
	return s, nil
}

func records(name string, i int) []dns.RR {
	hdr := func(t uint16) dns.RR_Header {
		return dns.RR_Header{Name: name, Rrtype: t, Class: dns.ClassINET, Ttl: 300}
	}
	return []dns.RR{
		&dns.A{Hdr: hdr(dns.TypeA), A: net.IPv4(192, 0, 2, byte(i))},
		&dns.A{Hdr: hdr(dns.TypeA), A: net.IPv4(198, 51, 100, byte(i))},
		&dns.AAAA{Hdr: hdr(dns.TypeAAAA), AAAA: net.ParseIP(fmt.Sprintf("2001:db8::%x", i+1))},
		&dns.MX{Hdr: hdr(dns.TypeMX), Preference: 10, Mx: "mail." + name},
		&dns.TXT{Hdr: hdr(dns.TypeTXT), Txt: []string{"v=spf1 include:_spf.example.net ~all"}},
	}
}

func (s *server) Inputs() int { return len(s.queries) / batch }

func (s *server) Op(i int, w io.Writer) error {
	for _, q := range s.queries[i*batch : (i+1)*batch] {
		var err error
		if s.hand {
			err = s.serveHand(q, w)
		} else {
			err = s.serve(q, w)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *server) serve(q []byte, w io.Writer) error {
	req := new(dns.Msg)
	if err := req.Unpack(q); err != nil {
		return err
	}
	resp := new(dns.Msg)
	s.answer(req, resp)
	out, err := resp.Pack()
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

// serveHand reuses the two message headers and the pack buffer.
func (s *server) serveHand(q []byte, w io.Writer) error {
	s.req = dns.Msg{}
	if err := s.req.Unpack(q); err != nil {
		return err
	}
	answers := s.resp.Answer[:0]
	s.resp = dns.Msg{Answer: answers}
	s.answer(&s.req, &s.resp)
	out, err := s.resp.PackBuffer(s.out)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

func (s *server) answer(req, resp *dns.Msg) {
	resp.SetReply(req)
	resp.Authoritative = true
	resp.Compress = true
	question := req.Question[0]
	rrs, ok := s.zone[strings.ToLower(question.Name)]
	if !ok {
		resp.Rcode = dns.RcodeNameError
	}
	for _, rr := range rrs {
		if rr.Header().Rrtype == question.Qtype {
			resp.Answer = append(resp.Answer, rr)
		}
	}
	if opt := req.IsEdns0(); opt != nil {
		resp.SetEdns0(1232, opt.Do())
	}
}
