package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type stat struct {
	key                   string
	count, bytes, slowest int
}

func makeLog(lines int) string {
	methods := []string{"GET", "POST", "PUT", "DELETE"}
	paths := []string{"/", "/users", "/users/profile", "/orders", "/orders/items", "/static/app.js", "/health", "/login"}
	var b strings.Builder
	x := 7
	for i := 0; i < lines; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		b.WriteString("2024-05-01T10:00:")
		b.WriteString(strconv.Itoa(10 + i%50))
		b.WriteString(" ")
		b.WriteString(methods[(x>>10)%4])
		b.WriteString(" ")
		b.WriteString(paths[(x>>13)%8])
		if x>>20&3 == 0 {
			b.WriteString("/")
			b.WriteString(strconv.Itoa(x >> 9 & 127))
		}
		b.WriteString(" 200 ")
		b.WriteString(strconv.Itoa(x >> 7 & 65535))
		b.WriteString(" ")
		b.WriteString(strconv.Itoa(x >> 16 & 1023))
		b.WriteString("ms\n")
	}
	return b.String()
}

func parse(line string, stats map[string]*stat) error {
	f := strings.Fields(line)
	if len(f) != 6 {
		return fmt.Errorf("%d fields", len(f))
	}
	size, err := strconv.Atoi(f[4])
	if err != nil {
		return err
	}
	ms, err := strconv.Atoi(strings.TrimSuffix(f[5], "ms"))
	if err != nil {
		return err
	}
	key := f[1] + " " + f[2]
	s := stats[key]
	if s == nil {
		s = &stat{key: key}
		stats[key] = s
	}
	s.count++
	s.bytes += size
	s.slowest = max(s.slowest, ms)
	return nil
}

func main() {
	log := makeLog(400000)
	stats := map[string]*stat{}
	bad := 0
	for _, line := range strings.Split(log, "\n") {
		if parse(line, stats) != nil {
			bad++
		}
	}
	all := []*stat{}
	for _, s := range stats {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].bytes != all[j].bytes {
			return all[i].bytes > all[j].bytes
		}
		return all[i].key < all[j].key
	})
	for _, s := range all[:10] {
		fmt.Printf("%-24s %6d %12d %5d\n", s.key, s.count, s.bytes, s.slowest)
	}
	fmt.Println(len(all), bad)
}
