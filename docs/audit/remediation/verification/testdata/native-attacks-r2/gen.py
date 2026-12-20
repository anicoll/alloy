import os
HDR='''package main

import (
	"reflect"
	"time"
)

var _ = reflect.ValueOf
var _ = time.Now

func use(int) {}
func recvOf(c chan int) int { return <-c }

'''
# consumption forms of ONE message from `done`
RECV={
'plain':'<-done',
'comma':'v, ok := <-done; _, _ = v, ok',
'commavar':'var v, ok = <-done; _, _ = v, ok',
'sel':'select { case v := <-done: _ = v }',
'seldef':'select { case v := <-done: _ = v; default: }',
'selmulti':'rdy := make(chan int, 1); rdy <- 9; select { case v := <-done: _ = v; case v := <-rdy: _ = v }',
'selnoassign':'select { case <-done: }',
'selnil':'var nilc chan int; select { case <-nilc: case <-done: }',
'defer':'func() { defer func() { <-done }() }()',
'deferdirect':'func() { defer recvOf(done) }()',
'reflrecv':'reflect.ValueOf(done).Recv()',
'reflsel':'reflect.Select([]reflect.SelectCase{{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(done)}})',
'reflrecvmain':'reflect.ValueOf(done).Recv()',
'ifexpr':'if <-done > 0 {}',
'call':'use(<-done)',
'arith':'_ = 1 + <-done',
'rangebreak':'for v := range done { _ = v; break }',
'helper':'recvOf(done)',
'mapch':'m := map[string]chan int{"a": done}; <-m["a"]',
'iface':'var i any = done; <-i.(chan int)',
'structf':'s := struct{ c chan int }{done}; <-s.c',
'closure':'f := func() int { return <-done }; f()',
'goinline':'fin := make(chan struct{}); go func() { <-done; close(fin) }(); <-fin',
'goinline2':'fin := make(chan struct{}, 1); go func() { <-done; fin <- struct{}{} }(); <-fin',
'timeafter':'select { case <-done: case <-time.After(time.Second): }',
'dirview':'var ro <-chan int = done; <-ro',
'tryrecv':'for i := 0; i < 1000; i++ { select { case <-done: i = 1000; default: time.Sleep(time.Millisecond) } }',
'method':'q := &Q{c: done}; q.get()',
'twostmt':'x := <-done\n\t_ = x',
'retfn':'_ = func() int { x := <-done; return x }()',
'sw':'switch <-done { default: }',
'forcond':'for i := <-done; i < 0; {}',
'goargs':'fin := make(chan struct{}); go func(x int) { close(fin) }(<-done); <-fin',
'deferarg':'func() { defer use(<-done) }()',
}
SEND={
'plain':'done <- 1',
'sel':'select { case done <- 1: }',
'seldef':'select { case done <- 1: default: }',
'map':'m := map[string]chan int{"a": done}; m["a"] <- 1',
'iface':'var i any = done; i.(chan int) <- 1',
'refl':'reflect.ValueOf(done).Send(reflect.ValueOf(1))',
'reflsel':'reflect.Select([]reflect.SelectCase{{Dir: reflect.SelectSend, Chan: reflect.ValueOf(done), Send: reflect.ValueOf(1)}})',
'struct':'s := struct{ c chan int }{done}; s.c <- 1',
'defer':'func() { defer func() { done <- 1 }() }()',
'trysend':'select { case done <- 1: default: }',
'helper':'sendTo(done, 1)',
'sendonly':'var so chan<- int = done; so <- 1',
}
EXTRA='''
type Q struct{ c chan int }
func (q *Q) get() int { return <-q.c }
func sendTo(c chan int, v int) { c <- v }
func return2() {}
'''
def block(s): return '\n\t'.join(s.split('\n'))

# T1: G1 reads a, sends msg1 via S1 (plain) ; R consumes msg1 via RECV[r]; G2 sends msg2 plain; main consumes msg2 via RECV[x]; a=nil. REAL: violation.
def t1(r,x):
    return HDR+EXTRA+'''
func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		%s
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		done <- 2
	}()
	time.Sleep(50 * time.Millisecond)
	%s
	a = nil
	time.Sleep(10 * time.Millisecond)
}
'''%(block(RECV[r]),block(RECV[x]))
# T2: G0 sends msg(unrelated) via SEND[s] first; then G1 reads a and sends plain; main one plain receive (gets unrelated); a=nil REAL violation
def t2(s,x):
    return HDR+EXTRA+'''
func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		%s
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	%s
	a = nil
	time.Sleep(10 * time.Millisecond)
}
'''%(block(SEND[s]),block(RECV[x]))
for r in RECV:
    # R side tests (recv of msg1 by exotic), main plain
    d='t1_R_%s'%r; os.makedirs(d,exist_ok=True)
    open(d+'/main.go','w').write(t1(r,'plain')); open(d+'/go.mod','w').write('module fx\n\ngo 1.21\n')
    d='t1_X_%s'%r; os.makedirs(d,exist_ok=True)
    open(d+'/main.go','w').write(t1('plain',r)); open(d+'/go.mod','w').write('module fx\n\ngo 1.21\n')
for s in SEND:
    d='t2_S_%s'%s; os.makedirs(d,exist_ok=True)
    open(d+'/main.go','w').write(t2(s,'plain')); open(d+'/go.mod','w').write('module fx\n\ngo 1.21\n')
