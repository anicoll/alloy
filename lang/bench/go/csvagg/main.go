package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type row struct {
	name, city, category string
	amount               float64
}

func fields(line string) []string {
	out := []string{}
	cur := []byte{}
	quoted := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '"' {
			quoted = !quoted
		} else if c == ',' && !quoted {
			out = append(out, string(cur))
			cur = cur[:0]
		} else {
			cur = append(cur, c)
		}
	}
	return append(out, string(cur))
}

func parse(text string) ([]row, error) {
	rows := []row{}
	for n, line := range strings.Split(text, "\n") {
		if n == 0 || len(line) == 0 {
			continue
		}
		f := fields(line)
		if len(f) != 4 {
			return nil, fmt.Errorf("line %d: %d fields", n+1, len(f))
		}
		amount, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row{f[0], strings.ToUpper(f[1]), f[2], amount})
	}
	return rows, nil
}

func generate(n int) string {
	cities := []string{"Adelaide", "Berlin", "Cape Town", "Dublin", "Edinburgh", "Fukuoka"}
	kinds := []string{"books", "\"food, drink\"", "tools", "toys"}
	var b strings.Builder
	b.WriteString("name,city,category,amount\n")
	x := 5
	for i := 0; i < n; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		fmt.Fprintf(&b, "customer %d,%s,%s,%d.%02d\n", x>>8&4095, cities[(x>>9)%6], kinds[(x>>15)&3], x>>18&511, (x>>5)%100)
	}
	return b.String()
}

func main() {
	rows, err := parse(generate(200000))
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	total := map[string]float64{}
	names := map[string]int{}
	for _, r := range rows {
		total[r.city+"/"+r.category] += r.amount
		names[r.name]++
	}
	keys := []string{}
	for k := range total {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%-24s %12.2f\n", k, total[k])
	}
	fmt.Println(len(names))
}
