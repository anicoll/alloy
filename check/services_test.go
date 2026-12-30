package check

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
	"github.com/anicoll/alloy/std"
)

// externUses says which service each C function that std declares gives access
// to. "" is for those that only compute, and for those that work on what the
// caller already has: a descriptor, a task, a channel.
var externUses = map[string]string{
	"files": `rt_open rt_open_file rt_remove rt_mkdir rt_stat rt_stat_full rt_readdir rt_chmod rt_symlink rt_rename
		rt_readlink rt_mktemp rt_tls_cert_load access`,
	"net":     `rt_net_listen rt_net_dial rt_net_lookup`,
	"exec":    `rt_spawn rt_communicate rt_wait rt_kill`,
	"env":     `rt_getenv rt_hostname`,
	"clock":   `rt_now_ns rt_mono_ns rt_chan_timer rt_chan_ticker`,
	"random":  `getentropy`,
	"stdio":   `rt_out_write rt_log_set_level`,
	"process": `rt_argc rt_argv rt_exit rt_getpid rt_chdir rt_getcwd rt_chan_signal rt_signal_ignore rt_signal_reset rt_test_next rt_test_end rt_test_leave rt_test_wait rt_test_tape`,
	"": `rt_out_flush rt_test_fail rt_check_draw rt_check_fail rt_check_done rt_write rt_read rt_close rt_file_size rt_isatty rt_pread rt_pwrite rt_fsync rt_fdatasync rt_ftruncate rt_seek rt_copy_fd rt_mmap_ro rt_munmap rt_madvise_seq dup
		rt_net_close rt_net_deadline rt_net_read rt_net_write rt_net_accept rt_net_shutdown rt_net_unlisten rt_net_addr
		rt_net_recvfrom rt_net_sendto rt_net_strerror rt_error_kind rt_net_alive rt_net_interrupt
		rt_tls_pem_check rt_tls_cert_retain rt_tls_cert_release rt_tls_cert_parse rt_tls_ctx_new rt_tls_ctx_retain
		rt_tls_ctx_release rt_tls_new rt_tls_free rt_tls_handshake rt_tls_read rt_tls_write rt_tls_push rt_tls_close_write
		rt_tls_spoil rt_tls_alive rt_tls_text rt_tls_version rt_aead_gcm rt_cleanse rt_ct_equal rt_crc32
		rt_strerror rt_http_date rt_log_level rt_zone rt_sleep_ns rt_fmt_float rt_parse_float rt_cancelled rt_scope_cancel
		rt_yield rt_num_cpus rt_task_wait rt_task_release rt_chan_new rt_chan_alarm rt_chan_ticker_stop
		rt_chan_retain rt_chan_release rt_chan_send rt_chan_recv rt_chan_close rt_chan_len rt_mutex_lock rt_mutex_unlock
		rt_rw_lock rt_rw_unlock rt_rw_poisoned rt_held_enter rt_held_leave rt_guard rt_net_reset_on_close rt_coro_new rt_coro_resume rt_coro_yield rt_coro_suspended rt_coro_free rt_keep rt_select
		rt_count_reset rt_count_zero rt_count_on rt_count_off rt_count_get rt_count_over
		memcmp memchr memrchr sin cos tan asin acos atan atan2 pow exp log log2 log10 cbrt hypot round fmod`,
}

// TestServices looks at every function of std that a program can call. One that
// gives access to a service without saying so in a "Uses:" line would let a
// dependency use the service unseen.
func TestServices(t *testing.T) {
	externs := map[string]string{}
	for name, names := range externUses {
		if name != "" && !slices.Contains(service.All, name) {
			t.Errorf("%s is no service", name)
		}
		for _, n := range strings.Fields(names) {
			externs[n] = name
		}
	}
	in := library(t)
	var d diag.List
	c := newChecker(in, &d)
	c.prelude = c.collect("", "prelude", pkgPrelude, in.Prelude)
	for _, name := range slices.Sorted(maps.Keys(in.Std)) {
		c.findPackage(c.prelude, name)
	}
	for i := 0; i < len(c.pkgList); i++ {
		c.link(c.pkgList[i])
	}
	marked := map[string][]string{} // "os.Open" -> its services
	for _, p := range c.pkgList {
		for _, fo := range p.funcs {
			c.prepare(fo)
			if s, ok := usesNote(fo.d.Doc); ok {
				marked[owner{pkg: p, decl: fo.d}.name()] = s
				for _, s := range s {
					if !slices.Contains(service.All, s) {
						t.Errorf("%s: %s is no service", fo.d.Pos, s)
					}
				}
			}
			if _, known := externs[fo.d.Name]; fo.d.Extern && !known {
				t.Errorf("%s: say in externUses which service %s gives access to", fo.d.Pos, fo.d.Name)
			}
		}
	}
	for _, p := range c.pkgList {
		c.checkPackage(p)
	}
	c.drain()
	c.finishConvs()
	if d.HasErrors() {
		t.Fatal(text(&d))
	}

	callable := func(fo *funcObj) bool {
		if fo.d.Extern || strings.HasPrefix(fo.d.Name, "__") && fo.pkg.kind != pkgPrelude && fo.pkg.path != "log" {
			return false
		}
		if fo.d.Recv != nil && strings.HasPrefix(typeString(fo.d.Recv.Type), "__") {
			return false
		}
		return exported(fo.d.Name) || fo.d.Recv != nil || fo.pkg.path == "log" || fo.pkg.kind == pkgPrelude
	}
	report := func(fo *funcObj, found map[string]string) {
		own, _ := usesNote(fo.d.Doc)
		if strings.Contains(fo.d.Doc, "Uses: nothing") {
			return
		}
		var missing, how []string
		for _, s := range service.All {
			// Whoever connects or prints sees the time there too.
			if s == "clock" && (slices.Contains(own, "net") || slices.Contains(own, "stdio") || found["net"] != "" || found["stdio"] != "") {
				continue
			}
			if found[s] != "" && !slices.Contains(own, s) {
				missing, how = append(missing, s), append(how, found[s])
			}
		}
		if len(missing) > 0 {
			t.Errorf("%s: %s needs the line \"// Uses: %s\" (%s)", fo.d.Pos, owner{pkg: fo.pkg, decl: fo.d}.name(), strings.Join(append(own, missing...), ", "), strings.Join(how, "; "))
		}
	}
	for _, p := range c.pkgList {
		for _, fo := range p.funcs {
			if !callable(fo) {
				continue
			}
			found := map[string]string{}
			if len(fo.insts) == 0 { // generic and not used: look at the names in its text
				textUses(t, p, fo, marked, externs, found)
				report(fo, found)
				continue
			}
			for _, in := range fo.insts {
				seen := map[*hir.Func]bool{in.hf: true}
				queue := []*hir.Func{in.hf}
				for i := 0; i < len(queue); i++ {
					h := queue[i]
					if h.Extern {
						if s := externs[h.Sym]; s != "" {
							found[s] = h.Sym
						}
						continue
					}
					if o := c.owners[h]; i > 0 && o.decl != nil {
						if services, ok := usesNote(o.decl.Doc); ok {
							for _, s := range services {
								found[s] = o.name()
							}
							continue
						}
					}
					for _, g := range c.deps[h] {
						if !seen[g] && !c.isConv(g) {
							seen[g] = true
							queue = append(queue, g)
						}
					}
				}
			}
			report(fo, found)
		}
	}
}

var word = regexp.MustCompile(`\b(?:([a-z0-9]+)\.)?(\w+)\(`)

func textUses(t *testing.T, p *pkg, fo *funcObj, marked map[string][]string, externs, found map[string]string) {
	src, err := std.FS.ReadFile(strings.TrimPrefix(fo.d.Pos.File, "std/"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	end := len(lines)
	if fo.d.Body != nil {
		end = fo.d.Body.End.Line
	}
	for _, m := range word.FindAllStringSubmatch(strings.Join(lines[fo.d.Pos.Line-1:end], "\n"), -1) {
		if s := externs[m[2]]; m[1] == "" && s != "" {
			found[s] = m[2]
		}
		name := m[1] + "." + m[2]
		if m[1] == "" {
			name = p.name + "." + m[2]
		}
		for _, s := range marked[name] {
			found[s] = name
		}
		if m[1] == "fmt" && (strings.HasPrefix(m[2], "Print") || strings.HasPrefix(m[2], "Eprint")) {
			found["stdio"] = "fmt." + m[2]
		}
	}
}
