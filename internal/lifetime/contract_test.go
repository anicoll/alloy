package lifetime_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

func analyseOwn(t *testing.T, scope load.Scope, set *contract.Set) *lifetime.Report {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "testdata", "xpkg", "app_ownalloc")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	prog.Scope = scope
	prog.Contracts = set
	return lifetime.Analyse(prog, "test")
}

func siteIn(t *testing.T, rep *lifetime.Report, fn string) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, "."+fn) {
			return s
		}
	}
	t.Fatalf("no site in %s", fn)
	return lifetime.SiteReport{}
}

func fileContracts(t *testing.T, body string) *contract.Set {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := contract.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func hasCode(s lifetime.SiteReport, code string) bool {
	for _, r := range s.Reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

const consumeContract = `{"contracts":[{"function":"example.com/processor_ok.Consume","source":"processor docs: argument is only read","params":{"0":{"read":true}}}]}`
const retainingContract = `{"contracts":[{"function":"example.com/processor_ok.Consume","source":"processor docs: argument is kept","params":{"0":{"read":true,"retain":true}}}]}`

func TestContractLiftsAnUnanalysedCalleeAndStaysConditional(t *testing.T) {
	// Without a contract the out-of-scope callee is opaque.
	base := siteIn(t, analyseOwn(t, load.Scope{}, nil), "viaFile")
	if !hasCode(base, "unmodelled_callee") || len(base.ConditionalOn) != 0 {
		t.Fatalf("baseline: reasons=%+v conditional=%v", base.Reasons, base.ConditionalOn)
	}

	with := siteIn(t, analyseOwn(t, load.Scope{}, fileContracts(t, consumeContract)), "viaFile")
	if hasCode(with, "unmodelled_callee") {
		t.Errorf("contract did not replace the unmodelled callee: %+v", with.Reasons)
	}
	if len(with.ConditionalOn) != 1 || with.ConditionalOn[0] != "example.com/processor_ok.Consume arg0 [trusted_contract: processor docs: argument is only read]" {
		t.Errorf("conditional_on = %v, want the contract named with its evidence class", with.ConditionalOn)
	}
}

func TestRetainingContractNeverUnlocksAnything(t *testing.T) {
	s := siteIn(t, analyseOwn(t, load.Scope{}, fileContracts(t, retainingContract)), "viaFile")
	if !hasCode(s, "unmodelled_callee") || len(s.ConditionalOn) != 0 {
		t.Errorf("a contract that says the callee retains must leave it unmodelled: %+v / %v", s.Reasons, s.ConditionalOn)
	}
}

func TestContractNeverOverridesAnAnalysedBody(t *testing.T) {
	// With dependencies in scope Consume's body is analysed; a contract
	// saying anything about it is ignored.
	s := siteIn(t, analyseOwn(t, load.Scope{Mode: load.ScopeDependencies}, fileContracts(t, retainingContract)), "viaFile")
	if len(s.ConditionalOn) != 0 {
		t.Errorf("contract consulted although the body is analysed: %v", s.ConditionalOn)
	}
}

func TestBuiltinContractsKeepTheirOwnEvidenceClass(t *testing.T) {
	s := siteIn(t, analyseOwn(t, load.Scope{}, contract.Builtin()), "viaBuiltin")
	var contractUse, audited bool
	for _, c := range s.ConditionalOn {
		contractUse = contractUse || strings.HasPrefix(c, "io.ReadFull arg1 [trusted_contract: io.ReadFull only")
		audited = audited || strings.Contains(c, "[package_summary: ")
	}
	if !contractUse || !audited {
		t.Errorf("conditional_on = %v, want io.ReadFull as a trusted contract and bytes.Equal as a package summary", s.ConditionalOn)
	}
	none := siteIn(t, analyseOwn(t, load.Scope{}, nil), "viaBuiltin")
	if len(none.ConditionalOn) != 0 || !hasCode(none, "unmodelled_callee") {
		t.Errorf("without -contracts the same site must stay unknown: %+v", none)
	}
}
