package iterlife_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

// trustVerdicts analyses a temporary module (#121 trusted assumptions).
// contracts, when set, is the body of a -contracts file.
func trustVerdicts(t *testing.T, contracts string, files map[string]string) map[string]*iterlife.Verdict {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module trustcase\n\ngo 1.24\n"
	if contracts != "" {
		files["contracts.json"] = contracts
	}
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	if contracts != "" {
		if prog.Contracts, err = contract.Load(filepath.Join(dir, "contracts.json")); err != nil {
			t.Fatal(err)
		}
	}
	g := flow.Build(prog)
	sums := effects.ComputeAll(g)
	out := map[string]*iterlife.Verdict{}
	for _, s := range g.AllocSites() {
		if v := iterlife.Analyse(g, s, sums); v.Eligibility != iterlife.NotApplicable {
			out[s.Function.Name()] = v
		}
	}
	return out
}

// An implementation in the program that keeps the slice falsifies the
// contract, so the assumption is not offered. The bystander with a
// different method name keeps the conditional verdict.
func TestViolatingImplementerDeclinesIOContract(t *testing.T) {
	vs := trustVerdicts(t, "", map[string]string{"main.go": `package main

import "io"

type keeper struct{ last []byte }

func (k *keeper) Write(p []byte) (int, error) { k.last = p; return len(p), nil }

type hoarder struct{ all [][]byte }

func (h *hoarder) Read(p []byte) (int, error) { h.all = append(h.all, p); return len(p), nil }

func write(w io.Writer, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
}

func readFull(r io.Reader, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		io.ReadFull(r, buf)
	}
}

func main() {
	write(&keeper{}, []string{"a"})
	readFull(&hoarder{}, 2)
}
`})
	for _, fn := range []string{"write", "readFull"} {
		v := vs[fn]
		if v == nil || v.Eligibility != iterlife.Ineligible || !strings.Contains(reasonCodes(v), "contract_violated_in_program") {
			t.Errorf("%s: a retaining implementation must decline the assumption: %+v", fn, v)
		}
	}
}

// bufio.ScanBytes returns a reslice of its argument as the token.
func TestScanBytesTokenIsNotNonRetaining(t *testing.T) {
	v := trustVerdicts(t, "", map[string]string{"main.go": `package main

import "bufio"

func scan(n int) []byte {
	var last []byte
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		buf[0] = byte(i)
		_, tok, _ := bufio.ScanBytes(buf, false)
		if i == 0 {
			last = tok
		}
	}
	return last
}

func main() { println(scan(3)[0]) }
`})["scan"]
	if v == nil || v.Eligibility != iterlife.Ineligible {
		t.Fatalf("the returned token aliases the buffer: %+v", v)
	}
}

// A contract used inside a callee must still make the caller's verdict
// conditional, with its evidence source named; it is never inferred. lib.Keep
// violates the contract and is outside the analysed scope.
func TestContractThroughCalleeStaysConditional(t *testing.T) {
	const contracts = `{"contracts":[{"function":"trustcase/lib.Keep","source":"lib README","params":{"0":{"read":true}}}]}`
	v := trustVerdicts(t, contracts, map[string]string{
		"lib/lib.go": "package lib\n\nvar last []byte\n\nfunc Keep(p []byte) { last = p }\n",
		"main.go": `package main

import "trustcase/lib"

func forward(p []byte) { lib.Keep(p) }

func loop(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		forward(buf)
	}
}

func main() { loop(2) }
`})["loop"]
	if v == nil || v.Eligibility != iterlife.Conditional || len(v.Assumptions) != 1 {
		t.Fatalf("want one conditional assumption: %+v", v)
	}
	if a := v.Assumptions[0]; a.Code != "external_contract" || !strings.Contains(a.Detail, "lib README") {
		t.Errorf("assumption must name its source: %+v", a)
	}
}

// Decoders call these methods with a pointer into the destination too.
func TestDecoderCustomMethodsDecline(t *testing.T) {
	vs := trustVerdicts(t, "", map[string]string{"main.go": `package main

import (
	"encoding/json"
	"encoding/xml"
)

var keptAttr *attr

type attr struct{ v string }

func (a *attr) UnmarshalXMLAttr(x xml.Attr) error { keptAttr = a; return nil }

var keptFrom *from

type from struct{ v string }

func (f *from) UnmarshalJSONFrom(any) error { keptFrom = f; return nil }

type xrec struct {
	A attr ` + "`xml:\"a,attr\"`" + `
}

type jrec struct{ F from }

func xmlLoop(in [][]byte) {
	for _, b := range in {
		r := &xrec{}
		xml.Unmarshal(b, r)
	}
}

func jsonLoop(in [][]byte) {
	for _, b := range in {
		r := &jrec{}
		json.Unmarshal(b, r)
	}
}

func main() {
	xmlLoop(nil)
	jsonLoop(nil)
}
`})
	for _, fn := range []string{"xmlLoop", "jsonLoop"} {
		if v := vs[fn]; v == nil || v.Eligibility != iterlife.Ineligible || !strings.Contains(reasonCodes(v), "custom_decoder") {
			t.Errorf("%s: %+v", fn, v)
		}
	}
}

// A Read can hand its slice to a Write, so a retaining method of either name
// breaks the assumption for calls to both.
func TestRetainingWriteReachedThroughReadDeclines(t *testing.T) {
	const keeper = `type keeper struct{ last []byte }

func (k *keeper) Write(p []byte) (int, error) { k.last = p; return len(p), nil }

func read(r io.Reader) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 8)
		r.Read(buf)
	}
}
`
	for name, src := range map[string]string{
		"TeeReader": "package main\n\nimport (\n\t\"io\"\n\t\"strings\"\n)\n\n" + keeper +
			"\nfunc main() { read(io.TeeReader(strings.NewReader(\"x\"), &keeper{})) }\n",
		"hand-written": "package main\n\nimport \"io\"\n\n" + keeper + `
type tee struct{ w io.Writer }

func (t tee) Read(p []byte) (int, error) { return t.w.Write(p[:1]) }

func main() { read(tee{&keeper{}}) }
`,
		"generic implementer": "package main\n\nimport \"io\"\n\n" + keeper + `
type sink[T any] struct{ last []byte }

func (s *sink[T]) Read(p []byte) (int, error) { s.last = p; return 0, nil }

func main() { read(&sink[int]{}) }
`,
		// A bodiless concrete method is under the same assumption.
		"bufio.Writer": "package main\n\nimport (\n\t\"bufio\"\n\t\"io\"\n)\n\n" + keeper + `
func write(w *bufio.Writer) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 8)
		w.Write(buf)
	}
}

func main() {
	var _ io.Reader
	write(bufio.NewWriter(&keeper{}))
}
`,
	} {
		fn := "read"
		if name == "bufio.Writer" {
			fn = "write"
		}
		v := trustVerdicts(t, "", map[string]string{"main.go": src})[fn]
		if v == nil || v.Eligibility != iterlife.Ineligible || !strings.Contains(reasonCodes(v), "contract_violated_in_program") {
			t.Errorf("%s: %+v", name, v)
		}
	}
}
