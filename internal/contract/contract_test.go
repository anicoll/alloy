package contract_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/summary"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "contracts.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const good = `{"name":"acme","contracts":[{"function":"example.com/x.Consume","source":"vendor docs section 3","params":{"0":{"read":true,"evidence":"language"}}}]}`

func TestFileContractsAreAlwaysTrustedContractsNeverProofs(t *testing.T) {
	s, err := contract.Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := s.Lookup("example.com/x.Consume", 0)
	if !ok || !e.Read || !e.NonRetaining() {
		t.Fatalf("lookup = %+v ok=%v", e, ok)
	}
	if e.Evidence != summary.EvidenceTrustedContract {
		t.Errorf("a file claiming evidence %q was accepted as such: got %q", "language", e.Evidence)
	}
	if e.Source != "vendor docs section 3" {
		t.Errorf("source = %q", e.Source)
	}
	if _, ok := s.Lookup("example.com/x.Consume", 1); ok {
		t.Error("contract applied to an argument it does not mention")
	}
	if _, ok := s.Lookup("example.com/x.Write", 0); ok {
		t.Error("contract invented for an unlisted function")
	}
}

func TestMalformedContractFilesAreRejected(t *testing.T) {
	for name, body := range map[string]string{
		"no source":     `{"contracts":[{"function":"a.B","params":{"0":{"read":true}}}]}`,
		"no function":   `{"contracts":[{"source":"s","params":{}}]}`,
		"bad index":     `{"contracts":[{"function":"a.B","source":"s","params":{"x":{"read":true}}}]}`,
		"unknown field": `{"contracts":[{"function":"a.B","source":"s","params":{},"trust_me":true}]}`,
		"not json":      `nope`,
	} {
		if _, err := contract.Load(write(t, body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestIDChangesWithContentAndDiffersFromBuiltin(t *testing.T) {
	a, _ := contract.Load(write(t, good))
	a2, _ := contract.Load(write(t, good))
	b, _ := contract.Load(write(t, strings.Replace(good, `"read":true`, `"write":true`, 1)))
	if a.ID() != a2.ID() {
		t.Error("same content, different ids")
	}
	if a.ID() == b.ID() {
		t.Error("different content, same id")
	}
	if contract.Builtin().ID() == a.ID() || contract.Builtin().ID() == "" {
		t.Error("builtin id not distinct")
	}
	var none *contract.Set
	if none.ID() != "" {
		t.Error("nil set has an id")
	}
	if _, ok := none.Lookup("io.ReadFull", 1); ok {
		t.Error("nil set answers lookups")
	}
}

func TestBuiltinKeepsEachEvidenceClass(t *testing.T) {
	b := contract.Builtin()
	if e, ok := b.Lookup("io.ReadFull", 1); !ok || e.Evidence != summary.EvidenceTrustedContract {
		t.Errorf("io.ReadFull = %+v ok=%v, want a trusted contract", e, ok)
	}
	if e, ok := b.Lookup("bytes.Equal", 0); !ok || e.Evidence != summary.EvidencePackageSummary {
		t.Errorf("bytes.Equal = %+v ok=%v, want an audited package summary", e, ok)
	}
	if _, ok := b.Lookup("example.com/x.Write", 0); ok {
		t.Error("a function name alone produced a contract")
	}
}
