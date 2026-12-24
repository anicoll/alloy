package check

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
)

// The functions of std/log take any number of values of any types, so they are
// expanded here like the fmt functions.

var logLevels = map[string]int{"Debug": -4, "Info": 0, "Warn": 4, "Error": 8}

// logPrints maps the Go log functions to the fmt function that builds their
// text and the function that takes it.
var logPrints = map[string][2]string{
	"Print": {"Sprint", "__print"}, "Println": {"Sprintln", "__print"}, "Printf": {"Sprintf", "__print"},
	"Fatal": {"Sprint", "__fatal"}, "Fatalln": {"Sprintln", "__fatal"}, "Fatalf": {"Sprintf", "__fatal"},
	"Panic": {"Sprint", "__panic"}, "Panicln": {"Sprintln", "__panic"}, "Panicf": {"Sprintf", "__panic"},
}

func isLogCall(name string) bool {
	_, level := logLevels[name]
	_, print := logPrints[name]
	return level || print
}

func (f *fn) logFunc(pos ast.Pos, name string, args ...*opd) *opd {
	p := f.c.pkgs["std/log"]
	fo, ok := p.objs[name].(*funcObj)
	if !ok {
		return f.bad(pos, "std/log has no function %s", name)
	}
	as := make([]arg, len(args))
	for i, o := range args {
		as[i].o = o
	}
	return f.callFunc(fo, nil, nil, as, nil, nil, pos)
}

func (f *fn) logCall(name string, args []arg, pos ast.Pos) *opd {
	c := f.c
	if pr, ok := logPrints[name]; ok {
		s := f.fmtCall(pr[0], args, pos)
		if s.isBad(c) {
			return s
		}
		return f.logFunc(pos, pr[1], s)
	}
	if len(args) == 0 || len(args)%2 == 0 {
		return f.bad(pos, "log.%s takes a message and then pairs of a key and a value", name)
	}
	level := logLevels[name]
	r := f.blockExpr(pos, func() *opd {
		on := f.logFunc(pos, "__enabled", f.intOpd(int64(level), pos))
		body := f.block(func() {
			msg := f.argOpd(&args[0], c.tString)
			if !msg.isBad(c) && !f.isString(msg) {
				f.errf(msg.pos, "the message of log.%s is a string", name)
				return
			}
			line := f.hidden("f", f.logFunc(pos, "__begin", f.intOpd(int64(level), pos)))
			if !msg.isBad(c) {
				f.sinkCall(line, "raw", pos, msg)
			}
			for i := 1; i+1 < len(args); i += 2 {
				k := f.argOpd(&args[i], c.tString)
				v := f.argOpd(&args[i+1], nil)
				if k.isBad(c) || v.isBad(c) {
					continue
				}
				if !f.isString(k) {
					f.errf(k.pos, "a key of log.%s is a string", name)
					continue
				}
				s := f.fmtCall("Sprint", []arg{{o: v}}, v.pos)
				if s.isBad(c) {
					continue
				}
				f.emitOK(pos, f.logFunc(pos, "__attr", line, k, f.hidden("v", s)))
			}
			f.emitOK(pos, f.logFunc(pos, "__emit", line))
		})
		f.emit(&hir.IfStmt{Cond: on.x, Then: body})
		return f.void(pos)
	})
	return r
}
