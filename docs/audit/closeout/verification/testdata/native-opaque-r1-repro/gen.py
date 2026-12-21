import os,sys
root="/home/anicoll/dev/alloy-wt/_verify-native-opaque/testdata/native_opaque"
T='''package main

import (
	"time"
%(imps)s
	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run
%(top)s
func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
%(pre)s
	go func() {
%(send)s
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- 2
	}()
	time.Sleep(150 * time.Millisecond)
	<-done
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
'''
V={}
def v(name,send,pre="",top="",imps=""): V[name]=dict(send=send,pre=pre,top=top,imps=imps)
# (1) foreign struct
v("f1_timer_C_store","t := time.NewTimer(time.Hour); t.C = done; _ = t","",)  # lhs foreign field
v("f2_foreign_struct_lit","_ = ptrCfg","","",'"net/http"')
V.pop("f2_foreign_struct_lit")
v("f2_http_server_ctx","var s http.Server; s.ConnState = nil; _ = s; o.SendAny(done)","","",'"net/http"')
v("f3_embed_foreign","s := S{}; s.Timer = time.NewTimer(0); <-s.C; done <- 1","","type S struct{ *time.Timer }\n")
v("f4_reflect_field","tm := &time.Timer{}; reflect.ValueOf(tm).Elem().Field(0).Set(reflect.ValueOf(done)); <-tm.C","","",'"reflect"')
v("f5_foreign_born_recv_shift","<-tm.C; done <- 1",'tm := time.NewTimer(time.Millisecond)',"")
# (2) own function then pass on
v("g1_own_closure","own(done, func(c chan int) { o.SendAny(c) })","","func own(c chan int, f func(chan int)) { f(c) }\n")
v("g2_own_defer","own(done)","","func own(c chan int) { defer o.SendAny(c) }\n")
v("g3_own_go","own(done)","","func own(c chan int) { go o.SendAny(c) ; time.Sleep(10*time.Millisecond)}\n")
v("g4_own_methodexpr","f := (*T).m; f(&T{}, done)","","type T struct{}\nfunc (*T) m(c chan int) { o.SendAny(c) }\n")
v("g5_own_generic","own(done)","","func own[C ~chan int](c C) { o.SendAny(c) }\n")
v("g6_own_generic_any","own(done)","","func own[C any](c C) { o.SendAny(c) }\n")
v("g7_own_closure_captured","own(done)","","func own(c chan int) { o.Run(func() { o.SendAny(c) }) }\n")
# (3) any hiding
v("h1_variadic_any","o.SendAnys(done)")
v("h2_own_variadic_any","logv(done)","","func logv(a ...any) { o.SendAnys(a...) }\n")
v("h3_embed_struct","w := W{done}; o.SendAny(w.C)","","type W struct{ C chan int }\n")
v("h4_map_key","m := map[chan int]int{}; m[done] = 1; for k := range m { o.SendAny(k) }")
v("h5_array","arr := [1]chan int{done}; o.SendAny(arr[0])")
v("h6_select_case","select { case ch <- done: default: }; o.SendAny(<-ch)",'ch := make(chan chan int, 1)')
v("h7_append_any","xs := append([]any{}, done); o.SendSlice(xs)")
v("h8_range_into_any","var v any; for _, v = range chs { }; o.SendAny(v)","chs := []chan int{done}")
v("h9_typeswitch","var x any; x = 1; _ = x; switch v := y().(type) { case chan int: v <- 1 }","","func y() any { return nil }\n")
v("h10_assign_tuple_any","var a any; var e error; a, e = ret(done); _ = e; o.SendAny(a)","","func ret(c chan int) (chan int, error) { return c, nil }\n")
v("h11_ptr_to_any","var a any; p := &a; *p = done; o.SendAny(a)")
v("h12_switch_case","switch done { case nil: }; select{default:}; var a any; _ = a;  o.SendAny(done)")
v("h13_funcreturn_any_via_closure","f := func() chan int { return done }; o.SendFn(func() any { return f() })")
v("h14_struct_copy_any","w := W{}; w.C = done; var a any = w; o.SendAny(a.(W).C)","","type W struct{ C chan int }\n")
v("h15_range_into_any_idx","var v any; for v = range chs2 { }; o.SendAny(<-v.(chan chan int))","chs2 := make(chan chan int,1)")
v("h16_print","println(done)")
# (4) unsafe/linkname
v("u1_unsafe_ptr","p := unsafe.Pointer(&done); o.SendAny(*(*chan int)(p))","","",'"unsafe"')
v("u2_unsafe_struct","type W struct{ C chan int }; w := W{}; w.C = done; p := unsafe.Pointer(&w); o.SendAny(*(*chan int)(p))","","",'"unsafe"')
v("u3_unsafe_adjacent","type W struct{ C chan int; n int }; w := &W{}; w.C = done; p := unsafe.Pointer(&w.n); o.SendAny(*(*chan int)(unsafe.Add(p,-8)))","","",'"unsafe"')
v("u4_linkname","chansend1(done, nil)","","//go:linkname chansend1 runtime.chansend1\nfunc chansend1(c chan int, elem *int)\n",'_ "unsafe"')
v("u5_uintptr","p := uintptr(unsafe.Pointer(&done)); o.SendAny(*(*chan int)(unsafe.Pointer(p)))","","",'"unsafe"')
# (5) global
v("k1_global_chan_struct","gw.C = done; o.Take(func(){ }); o.SendFn(getg)","","type W struct{ C chan int }\nvar gw W\nfunc getg() any { return gw.C }\n")
v("k2_global_via_ptr","p := &gs; *p = append(*p, done); o.Take(func() { o.SendAny(gs[0]) }); o.Fire()","","var gs []chan int\n")
v("k3_global_closure_passed","p := &gs; *p = append(*p, done); o.Take(fn); o.Fire()","","var gs []chan int\nfunc fn() { o.SendAny(gs[0]) }\n")
v("k4_global_method_value","p := &gh; p.C = done; o.Take(gh.Fire)","","type H struct{ C chan int }\nfunc (h *H) Fire() { o.SendAny(h.C) }\nvar gh H\n")
v("k5_global_funcvalue_ret","p := &gs; *p = append(*p, done); o.SendFn(fn2)","","var gs []chan int\nfunc fn2() any { return gs[0] }\n")
v("k6_global_ptr_hold","p := &gs; *p = append(*p, done); o.Take(func(){ for _, c := range gs { c <- 1 } }); o.Fire()","","var gs []chan int\n")
v("k7_global_foreign_struct_slot","gtm.C = done","","var gtm time.Timer\n")
for n,d in V.items():
    os.makedirs(f"{root}/{n}",exist_ok=True)
    open(f"{root}/{n}/main.go","w").write(T%d)
