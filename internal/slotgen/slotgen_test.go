package slotgen_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/slotgen"
)

func analyse(t *testing.T) (*slotgen.Report, map[string]slotgen.Site) {
	t.Helper()
	wd, _ := os.Getwd()
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "slotgen")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := slotgen.Analyse(prog, "test")
	by := map[string]slotgen.Site{}
	for _, s := range rep.Sites {
		name := s.Function[strings.LastIndex(s.Function, ".")+1:]
		if _, dup := by[name]; dup {
			t.Fatalf("fixture function %s stores twice", name)
		}
		by[name] = s
	}
	return rep, by
}

func codes(s slotgen.Site) map[string]bool {
	m := map[string]bool{}
	for _, b := range s.Blockers {
		m[b.Code] = true
	}
	return m
}

func hasFact(s slotgen.Site, f string) bool {
	for _, x := range s.Facts {
		if x == f {
			return true
		}
	}
	return false
}

// Every store in the fixture is judged on its own container and readers.
// An eligible store must have no blocker; a blocked store must name the
// reason the fixture was built to provoke, and must not be eligible.
func TestSlotStoresAreJudgedByTheirReaders(t *testing.T) {
	_, by := analyse(t)
	eligible := []string{"PutNilChecked", "PutRanged", "PutFresh", "PutFilled", "PutAppended", "PutTable", "PutAfterRead", "PutLockedCopy", "PutEvicting"}
	for _, fn := range eligible {
		s, ok := by[fn]
		if !ok || len(s.Eligible) != 1 || len(s.Blockers) != 0 || s.Value != slotgen.OwnedFresh {
			t.Errorf("%s must be eligible for per-slot reuse: %+v", fn, s)
		}
	}
	blocked := map[string]string{
		"PutBorrowed": slotgen.ValueBorrowed,
		"PutReturned": slotgen.ReaderReturns,
		"PutSurvivor": slotgen.SurvivingReader,
		"PutInterior": slotgen.ReaderRetains,
		"PutCapped":   slotgen.CapObservable,
		"PutSliced":   slotgen.UnboundedSlots,
		"PutMapped":   slotgen.UnboundedSlots,
		"EvictOne":    slotgen.EvictionOnly,
		"PutEscaping": slotgen.ContainerEscapes,
		"PutCopied":   slotgen.ContainerCopied,
		"PutAliased":  slotgen.ValueAliased,
		"PutShared":   slotgen.ConcurrentAccess,
		"PutPointers": slotgen.PointerElements,
	}
	// A deferred unlock makes the result a stored local, so the returning
	// reader is reported as retaining: still a blocker, still named.
	if s := by["PutLocked"]; len(s.Eligible) != 0 || !(codes(s)[slotgen.ReaderReturns] || codes(s)[slotgen.ReaderRetains]) {
		t.Errorf("PutLocked must be blocked by its returning reader: %+v", s)
	}
	for fn, code := range blocked {
		s, ok := by[fn]
		if !ok {
			t.Errorf("%s: no store found", fn)
			continue
		}
		if len(s.Eligible) != 0 || !codes(s)[code] {
			t.Errorf("%s must be blocked by %s: %+v", fn, code, s)
		}
	}
}

// Assignment alone does not make the cache the owner: the borrowed input
// stays accessible to the caller, while a fresh copy is exclusive.
func TestBorrowedAndFreshValuesAreDistinguished(t *testing.T) {
	_, by := analyse(t)
	if by["PutBorrowed"].Value != slotgen.Borrowed || by["PutFresh"].Value != slotgen.OwnedFresh || by["PutAliased"].Value != slotgen.Aliased {
		t.Errorf("ownership classes wrong: borrowed=%s fresh=%s aliased=%s", by["PutBorrowed"].Value, by["PutFresh"].Value, by["PutAliased"].Value)
	}
}

// A read that finishes before the replacement is not a surviving reader;
// one used after it is. The same container shape, only the order differs.
func TestSurvivingReaderDependsOnOrder(t *testing.T) {
	_, by := analyse(t)
	if hasFact(by["PutAfterRead"], slotgen.SurvivingReader) {
		t.Errorf("a read finished before the store must not survive: %+v", by["PutAfterRead"])
	}
	if !hasFact(by["PutSurvivor"], slotgen.SurvivingReader) {
		t.Errorf("a read used after the store must survive: %+v", by["PutSurvivor"])
	}
}

// A mutex protects retrieval of the slice header, not the reader's use of
// the backing storage. The lock is a recorded fact, and a returning reader
// blocks the store even though both sides lock; a reader that copies out
// under the lock does not.
func TestLockedRetrievalDoesNotBoundReaderLifetime(t *testing.T) {
	_, by := analyse(t)
	if !hasFact(by["PutLocked"], slotgen.LockProtected) || len(by["PutLocked"].Eligible) != 0 {
		t.Errorf("a locked store with a returning reader must be blocked and record the lock: %+v", by["PutLocked"])
	}
	if !hasFact(by["PutLockedCopy"], slotgen.LockProtected) || len(by["PutLockedCopy"].Eligible) != 1 {
		t.Errorf("a locked store whose readers copy out is eligible and records the lock: %+v", by["PutLockedCopy"])
	}
}

// Replacement operations are represented as events on a root: the root
// lists its readers, an eviction is a store of nil, a map delete is an
// eviction, and the report counts them.
func TestRootsReadersAndEvictions(t *testing.T) {
	rep, by := analyse(t)
	roots := map[string]slotgen.Root{}
	for _, r := range rep.Roots {
		roots[r.ID] = r
	}
	fresh := roots["slotgen.Fresh.slots"]
	if fresh.Kind != slotgen.FixedArray || fresh.Slots != 8 || len(fresh.Readers) != 2 || fresh.Stores != 2 {
		t.Errorf("fixed-size root: %+v", fresh)
	}
	if r := roots["slotgen.table"]; r.Kind != slotgen.FixedArray || r.Slots != 4 {
		t.Errorf("a package-level array is a persistent root: %+v", r)
	}
	if by["EvictOne"].Op != "evict" || by["DropMapped"].Op != "delete" {
		t.Errorf("evictions: %+v %+v", by["EvictOne"], by["DropMapped"])
	}
	var returned bool
	for _, rd := range roots["slotgen.Returned.slots"].Readers {
		returned = returned || rd.Kind == slotgen.ReturnedAlias
	}
	if !returned {
		t.Errorf("a reader returning slot content is a returned alias: %+v", roots["slotgen.Returned.slots"])
	}
	if rep.Summary.Evictions != 2 || rep.Summary.Eligible != 9 {
		t.Errorf("summary: %+v", rep.Summary)
	}
	// A fresh value fully written by copy or built by append(nil, ...) is
	// recorded, so the transformation can skip zeroing.
	if !hasFact(by["PutFresh"], slotgen.FullyOverwritten) || !hasFact(by["PutAppended"], slotgen.FullyOverwritten) || hasFact(by["PutFilled"], slotgen.FullyOverwritten) {
		t.Errorf("fully-overwritten facts wrong: %v %v %v", by["PutFresh"].Facts, by["PutAppended"].Facts, by["PutFilled"].Facts)
	}
}

// Audit regressions (#92): a reader started by a callback API is
// concurrent, and a container converted to an interface or unsafe.Pointer is
// not modelled, so neither store may be eligible.
func TestAuditCallbackReadersAndReflectBlockReuse(t *testing.T) {
	for dir, code := range map[string]string{
		"cc004_wg_go":          slotgen.ConcurrentAccess,
		"cc004_afterfunc":      slotgen.ConcurrentAccess,
		"st004_reflect_unsafe": slotgen.ReflectReach,
	} {
		wd, _ := os.Getwd()
		prog, err := load.Load(load.Options{Dir: filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "slots_audit", dir), Patterns: []string{"."}})
		if err != nil {
			t.Fatal(err)
		}
		rep := slotgen.Analyse(prog, "test")
		for _, s := range rep.Sites {
			if strings.HasSuffix(s.Function, ".Put") && len(s.Eligible) != 0 && s.Root != "slotfix.M.m" && s.Root != "slotfix.S.s" {
				t.Errorf("%s: %s must not be eligible: %+v", dir, s.Root, s)
			}
			if strings.HasSuffix(s.Function, ".Put") && (s.Root == "slotfix.A.slots" || s.Root == "slotfix.B.slots" || dir != "st004_reflect_unsafe") && !codes(s)[code] {
				t.Errorf("%s: %s must be blocked by %s: %+v", dir, s.Root, code, s.Blockers)
			}
		}
	}
}
