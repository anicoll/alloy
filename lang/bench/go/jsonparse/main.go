package main

import (
	"fmt"
	"strconv"
	"strings"
)

type Item struct {
	id    int
	name  string
	score int
}

func document(n int) string {
	var b strings.Builder
	b.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("{\"id\":")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(",\"name\":\"item")
		b.WriteString(strconv.Itoa(i * 37 % 1000))
		b.WriteString("\",\"score\":")
		b.WriteString(strconv.Itoa(i * 7919 % 10007))
		b.WriteByte('}')
	}
	b.WriteByte(']')
	return b.String()
}

func number(s string, pos *int) int {
	v := 0
	p := *pos
	for s[p] >= '0' && s[p] <= '9' {
		v = v*10 + int(s[p]-'0')
		p++
	}
	*pos = p
	return v
}

func text(s string, pos *int) string {
	start := *pos + 1
	p := start
	for s[p] != '"' {
		p++
	}
	*pos = p + 1
	return s[start:p]
}

func parse(s string) []Item {
	items := []Item{}
	pos := 1
	for s[pos] == '{' {
		pos++
		item := Item{}
		for s[pos] == '"' {
			key := text(s, &pos)
			pos++
			if key == "id" {
				item.id = number(s, &pos)
			} else if key == "name" {
				item.name = text(s, &pos)
			} else {
				item.score = number(s, &pos)
			}
			if s[pos] == ',' {
				pos++
			}
		}
		items = append(items, item)
		pos++
		if s[pos] == ',' {
			pos++
		}
	}
	return items
}

func main() {
	doc := document(100000)
	total := 0
	for round := 0; round < 10; round++ {
		items := parse(doc)
		for _, it := range items {
			total += it.id + it.score + len(it.name)
		}
	}
	fmt.Println(len(doc), total)
}
