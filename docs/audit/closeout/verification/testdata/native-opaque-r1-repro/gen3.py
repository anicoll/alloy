exec(open('/tmp/claude-1000/s/448568386658/scratchpad/gen.py').read().split("V={}")[0])
V={}
def v(name,send,pre="",top="",imps=""): V[name]=dict(send=send,pre=pre,top=top,imps=imps)
v("n3b_tuple_call_any","take2(two(done))","","func two(c chan int) (chan int, int) { return c, 1 }\nfunc take2(a any, n int) { o.SendTup(a, n) }\n")
v("n1b_append_in_fn","o.SendSlice(mk(done))","","func mk(c chan int) []any { xs := []any{}; xs = append(xs, c); return xs }\n")
v("n9b_linkname_reflect","one := 1; chansend0(done, &one, false)","","//go:linkname chansend0 reflect.chansend0\nfunc chansend0(c chan int, v *int, nb bool) bool\n",'_ "unsafe"')
v("n9c_linkname_runtime_reflect","one := 1; chansend(done, &one)","","//go:linkname chansend runtime.reflect_chansend\nfunc chansend(c chan int, v *int) bool\n",'_ "unsafe"')
v("n12_clean_sanity_range","for _, c := range []chan int{done} { c <- 1 }")
v("n13_range_local_ok","chs := make([]chan int,1); chs[0]=done; for _, c := range chs { c <- 1 }")
for n,d in V.items():
    os.makedirs(f"{root}/{n}",exist_ok=True)
    open(f"{root}/{n}/main.go","w").write(T%d)
