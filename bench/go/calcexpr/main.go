package main

import (
	"errors"
	"fmt"
	"strconv"
)

type kind int

const (
	num kind = iota
	name
	op
	end
)

type token struct {
	kind  kind
	text  string
	value int
}

type expr interface {
	eval(vars map[string]int) (int, error)
}
type lit int
type variable string
type neg struct{ x expr }
type bin struct {
	op   byte
	a, b expr
}

func (e lit) eval(map[string]int) (int, error) { return int(e), nil }
func (e variable) eval(vars map[string]int) (int, error) {
	if v, ok := vars[string(e)]; ok {
		return v, nil
	}
	return 0, fmt.Errorf("unknown variable %s", string(e))
}
func (e neg) eval(vars map[string]int) (int, error) {
	x, err := e.x.eval(vars)
	return -x, err
}
func (e *bin) eval(vars map[string]int) (int, error) {
	x, err := e.a.eval(vars)
	if err != nil {
		return 0, err
	}
	y, err := e.b.eval(vars)
	if err != nil {
		return 0, err
	}
	switch e.op {
	case '+':
		return x + y, nil
	case '-':
		return x - y, nil
	case '*':
		return x * y, nil
	}
	if y == 0 {
		return 0, errors.New("division by zero")
	}
	return x / y, nil
}

func tokenize(src string) ([]token, error) {
	toks := []token{}
	for i := 0; i < len(src); {
		c := src[i]
		start := i
		switch {
		case c == ' ':
			i++
		case c >= '0' && c <= '9':
			v := 0
			for i < len(src) && src[i] >= '0' && src[i] <= '9' {
				v = v*10 + int(src[i]-'0')
				i++
			}
			toks = append(toks, token{num, src[start:i], v})
		case c >= 'a' && c <= 'z':
			for i < len(src) && src[i] >= 'a' && src[i] <= 'z' {
				i++
			}
			toks = append(toks, token{name, src[start:i], 0})
		case c == '+' || c == '-' || c == '*' || c == '/' || c == '(' || c == ')':
			toks = append(toks, token{op, src[i : i+1], 0})
			i++
		default:
			return nil, fmt.Errorf("bad character %q at %d", c, i)
		}
	}
	return append(toks, token{end, "", 0}), nil
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) isOp(o byte) bool {
	t := p.toks[p.pos]
	return t.kind == op && t.text[0] == o
}

func (p *parser) sum() (expr, error) {
	left, err := p.product()
	if err != nil {
		return nil, err
	}
	for p.isOp('+') || p.isOp('-') {
		o := p.toks[p.pos].text[0]
		p.pos++
		right, err := p.product()
		if err != nil {
			return nil, err
		}
		left = &bin{o, left, right}
	}
	return left, nil
}

func (p *parser) product() (expr, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.isOp('*') || p.isOp('/') {
		o := p.toks[p.pos].text[0]
		p.pos++
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		left = &bin{o, left, right}
	}
	return left, nil
}

func (p *parser) unary() (expr, error) {
	if p.isOp('-') {
		p.pos++
		x, err := p.unary()
		return neg{x}, err
	}
	if p.isOp('(') {
		p.pos++
		e, err := p.sum()
		if err != nil {
			return nil, err
		}
		if !p.isOp(')') {
			return nil, errors.New("missing )")
		}
		p.pos++
		return e, nil
	}
	t := p.toks[p.pos]
	p.pos++
	switch t.kind {
	case num:
		return lit(t.value), nil
	case name:
		return variable(t.text), nil
	}
	return nil, fmt.Errorf("unexpected token at %d", p.pos-1)
}

func run(src string, vars map[string]int) (int, error) {
	toks, err := tokenize(src)
	if err != nil {
		return 0, err
	}
	p := parser{toks: toks}
	e, err := p.sum()
	if err != nil {
		return 0, err
	}
	return e.eval(vars)
}

func main() {
	vars := map[string]int{"width": 12, "height": 7, "x": 3, "count": 1000}
	total, bad := 0, 0
	for i := 0; i < 200000; i++ {
		n := strconv.Itoa(i % 1000)
		src := "(" + n + " + width) * height - x * (count - " + n + ") / (x + " + n + " % 7)"
		if i%100 != 0 {
			src = "(" + n + " + width) * height - x * (count - " + n + ") / (x + " + n + ") + -(x * x - 5)"
		}
		if v, err := run(src, vars); err != nil {
			bad++
		} else {
			total += v
		}
	}
	fmt.Println(total, bad)
}
