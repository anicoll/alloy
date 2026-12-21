exec(open('/tmp/claude-1000/s/448568386658/scratchpad/gen.py').read().split("V={}")[0])
V={}
H='opq "github.com/anicoll/alloy/testdata/native_opaque/helper"'
def v(name,send,pre="",top="",imps=H): V[name]=dict(send=send,pre=pre,top=top,imps=imps)
v("s1_foreign_field_store","opq.Run(c)","var c opq.Config\nc.Out = done")
v("s2_unkeyed_lit","opq.Run(c)","c := opq.Config{done}")
v("s3_ptr_field","opq.Run(*p)","p := &opq.Config{}\np.Out = done")
v("s4_embed_own","opq.Run(e.Config)","var e E\ne.Out = done","type E struct{ opq.Config }\n")
v("s5_deref_assign","opq.Run(*p)","p := new(opq.Config)\n*p = opq.Config{Out: done}")
v("s6_copy_struct","opq.Run(c)","var c opq.Config\nvar m map[string]opq.Config = map[string]opq.Config{}\nm[\"a\"] = c; c = m[\"a\"]; c.Out = done")
v("s7_chan_of_foreign_struct","opq.Run(<-cc)","cc := make(chan opq.Config, 1)\nvar c opq.Config\nc.Out = done\ncc <- c")
v("s8_own_struct_embed_ptr_foreign","opq.Run(*e.Config)","var e E2\ne.Config = &opq.Config{}\ne.Out = done","type E2 struct{ *opq.Config }\n")
for n,d in V.items():
    os.makedirs(f"{root}/{n}",exist_ok=True)
    open(f"{root}/{n}/main.go","w").write(T%d)
