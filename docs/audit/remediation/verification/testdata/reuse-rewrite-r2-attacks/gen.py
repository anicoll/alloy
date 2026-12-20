import os
HDR='''package main

import (
	"fmt"
	"runtime"
%IMPORTS%)

var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func measure() {
	if h := heapMiB(); h > peak {
		peak = h
	}
}

func use(buf []byte) {
	for j := 0; j < len(buf); j += 4096 {
		buf[j] = byte(j)
	}
	sum += int(buf[4096])
}
'''
def LOOP(rec, post=''):
    return '''for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			%s
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
	%s''' % (rec, post)
cases={}
def add(name, imports, body, main):
    cases[name]=(imports,body,main)
MAINF='func main() {\n%s\n\tfmt.Println("heap MiB at deepest point:", peak, sum)\n}\n'
# 1 recursion after loop
add('after_loop','','''var f func(int)
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
	}
	if depth > 0 {
		f(depth - 1)
	} else {
		measure()
	}
}
''',MAINF%'\tf = walk\n\twalk(100)')
# 2 embedded interface promoted through struct
add('embed_iface','','''type W interface{ Walk(int) }
type Base struct{ W }
type Impl struct{ Base }
func (r *Impl) Walk(depth int) {
	'''+LOOP('r.Base.Walk(depth - 1)')+'''
}
''',MAINF%'\ti := &Impl{}\n\ti.Base.W = i\n\ti.Walk(100)')
add('embed_iface_promoted','','''type W interface{ Walk(int) }
type Impl struct{ W }
func (r *Impl) Walk(depth int) {
	'''+LOOP('r.W.Walk(depth - 1)')+'''
}
type Outer struct{ *Impl }
''',MAINF%'\ti := &Impl{}\n\ti.W = i\n\to := Outer{i}\n\to.Walk(100)')
# promoted via embedded struct, method re-enters through outer
add('promoted_outer','','''type Inner struct{ outer interface{ Walk(int) } }
func (n *Inner) Walk(depth int) {
	'''+LOOP('n.outer.Walk(depth - 1)')+'''
}
type Outer struct{ Inner }
''',MAINF%'\to := &Outer{}\n\to.outer = o\n\to.Walk(100)')
# method expression
add('method_expr','','''type T struct{}
func (T) Walk(depth int) {
	'''+LOOP('T.Walk(T{}, depth - 1)')+'''
}
''',MAINF%'\tT{}.Walk(100)')
add('method_expr_ptr','','''type T struct{}
func (t *T) Walk(depth int) {
	'''+LOOP('(*T).Walk(t, depth - 1)')+'''
}
''',MAINF%'\tt := &T{}\n\tt.Walk(100)')
# method expr stored then called
add('method_expr_var','','''type T struct{}
var g func(T, int)
func init() { g = T.Walk }
func (T) Walk(depth int) {
	'''+LOOP('g(T{}, depth - 1)')+'''
}
''',MAINF%'\tT{}.Walk(100)')
# reflect Call
add('reflect_call','\t"reflect"\n','''func walk(depth int) {
	'''+LOOP('reflect.ValueOf(walk).Call([]reflect.Value{reflect.ValueOf(depth - 1)})')+'''
}
''',MAINF%'\twalk(100)')
add('reflect_method','\t"reflect"\n','''type T struct{}
func (T) Walk(depth int) {
	'''+LOOP('reflect.ValueOf(T{}).MethodByName("Walk").Call([]reflect.Value{reflect.ValueOf(depth - 1)})')+'''
}
''',MAINF%'\tT{}.Walk(100)')
# sort.Slice
add('sort_slice','\t"sort"\n','''func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			s := []int{2, 1}
			sort.Slice(s, func(a, b int) bool { walk(depth - 1); return s[a] < s[b] })
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\twalk(100)')
add('slices_sortfunc','\t"slices"\n','''var cmp func(a, b int) int
var dd int
func walk(depth int) {
	'''+LOOP('s := []int{2, 1}\n\t\t\tslices.SortFunc(s, cmp)')+'''
}
''',MAINF%'\tcmp = func(a, b int) int { dd++; if dd < 100 { walk(1) } else if dd == 100 { measure() }; return a - b }\n\twalk(1)')
# once.Do
add('sync_once','\t"sync"\n','''func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			var o sync.Once
			o.Do(func() { walk(depth - 1) })
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\twalk(100)')
# callback map at init
add('callback_map','','''var handlers = map[string]func(int){}
func init() { handlers["w"] = walk }
func walk(depth int) {
	'''+LOOP('handlers["w"](depth - 1)')+'''
}
''',MAINF%'\twalk(100)')
# http handler registry
add('http_handler','\t"net/http"\n\t"net/http/httptest"\n','''type H struct{}
func (H) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	depth := 100
	if v := r.Header.Get("D"); v != "" { fmt.Sscan(v, &depth) }
	walk(depth, w)
}
var mux = http.NewServeMux()
func init() { mux.Handle("/", H{}) }
func walk(depth int, w http.ResponseWriter) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("D", fmt.Sprint(depth-1))
			mux.ServeHTTP(w, req)
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\tmux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))')
# fmt.Sprint String
add('fmt_stringer','','''type T struct{ d int }
func (t T) String() string { walk(t.d - 1); return "x" }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			_ = fmt.Sprint(T{depth})
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\twalk(100)')
add('fmt_stringer_any','','''type T struct{ d int }
func (t T) String() string { walk(t.d - 1); return "x" }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			var a any = T{depth}
			_ = fmt.Sprint(a)
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\twalk(100)')
# log.SetOutput hidden dispatch
add('log_setoutput','\t"log"\n','''type W struct{}
var depthv int
func (W) Write(p []byte) (int, error) { walk(depthv - 1); return len(p), nil }
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			depthv = depth
			log.Print("x")
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\tlog.SetOutput(W{})\n\tlog.SetFlags(0)\n\twalk(100)')
# channel-driven
add('chan_driven','','''var req = make(chan int)
var done = make(chan bool)
func worker() {
	for d := range req {
		go run(d)
	}
}
func run(d int) { walk(d); done <- true }
func walk(depth int) {
	'''+LOOP('req <- depth - 1\n\t\t\t<-done')+'''
}
''',MAINF%'\tgo worker()\n\twalk(100)')
# goroutine via closure
add('goroutine_lit','','''func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			done := make(chan bool)
			go func() { walk(depth - 1); done <- true }()
			<-done
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}
}
''',MAINF%'\twalk(100)')
# mutual: only one side has loop (static)
add('mutual_one','','''func a(depth int) {
	'''+LOOP('b(depth - 1)')+'''
}
func b(depth int) { a(depth) }
''',MAINF%'\ta(100)')
# mutual via func value, loop side not value but other side is
add('mutual_fv','','''var fb func(int)
func a(depth int) {
	'''+LOOP('fb(depth - 1)')+'''
}
func b(depth int) { a(depth) }
''',MAINF%'\tfb = b\n\ta(100)')
# loop side only reachable via static from function-value
add('via_static_from_value','','''var fb func(int)
func a(depth int) {
	'''+LOOP('fb(depth - 1)')+'''
}
func b(depth int) { a(depth) }
func c(depth int) { b(depth) }
''',MAINF%'\tfb = c\n\ta(100)')
# loop calls a helper in same package that does dyn
add('helper_dyn','','''var fb func(int)
func help(d int) { fb(d) }
func a(depth int) {
	'''+LOOP('help(depth - 1)')+'''
}
''',MAINF%'\tfb = a\n\ta(100)')
# generic method with embedded
add('generic_type_method','','''type G[T any] struct{ f func(int) }
func (g *G[T]) Walk(depth int) {
	'''+LOOP('g.f(depth - 1)')+'''
}
''',MAINF%'\tg := &G[int]{}\n\tg.f = g.Walk\n\tg.Walk(100)')
# defer in loop recursion? defer after loop
add('defer_after','','''var f func(int)
func walk(depth int) {
	if depth > 0 { defer f(depth - 1) }
	'''+LOOP('')+'''
}
''',MAINF%'\tf = walk\n\twalk(100)')
for n,(imp,body,main) in cases.items():
    os.makedirs(n,exist_ok=True)
    open(n+'/go.mod','w').write('module scratch\n\ngo 1.22\n')
    open(n+'/main.go','w').write(HDR.replace('%IMPORTS%',imp)+body+'\n'+main)
print(len(cases))
