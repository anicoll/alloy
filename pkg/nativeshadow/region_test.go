package nativeshadow

import "testing"

func codes(tr *Tracker) map[string]bool {
	m := map[string]bool{}
	for _, v := range tr.Violations() {
		m[v.Code] = true
	}
	return m
}

func TestRegionLifecycleIsClean(t *testing.T) {
	tr := NewTracker()
	r := tr.RegionCreate("plan", "a.go:1")
	for gen := 0; gen < 3; gen++ {
		a := make([]byte, 16)
		b := make([]byte, 8)
		tr.RegionAllocate(r, "a.go:2", "a.go:2", a)
		tr.RegionAllocate(r, "a.go:3", "a.go:3", b)
		tr.RegionAccess(r, a, "a.go:4")
		tr.RegionAccess(r, b, "a.go:5")
		if gen < 2 {
			tr.RegionReset(r, "a.go:6")
		}
	}
	tr.RegionRelease(r, "a.go:7")
	tr.Finish()
	if v := tr.Violations(); len(v) != 0 {
		t.Fatalf("valid region lifecycle flagged: %+v", v)
	}
	if r.Gen != 2 {
		t.Fatalf("generations: %d", r.Gen)
	}
}

func TestSeededRegionFailuresAreDetected(t *testing.T) {
	t.Run("access after release", func(t *testing.T) {
		tr := NewTracker()
		r := tr.RegionCreate("p", "x:1")
		a := make([]byte, 16)
		tr.RegionAllocate(r, "x:2", "x:2", a)
		tr.RegionRelease(r, "x:3")
		tr.LoadValue(a, "x:4")
		if !codes(tr)["region_access_after_release"] {
			t.Fatalf("%v", tr.Violations())
		}
	})
	t.Run("access through child after reuse", func(t *testing.T) {
		tr := NewTracker()
		r := tr.RegionCreate("p", "x:1")
		a := make([]byte, 16)
		tr.RegionAllocate(r, "x:2", "x:2", a)
		tr.RegionReset(r, "x:3")
		tr.LoadValue(a, "x:4")
		if !codes(tr)["region_access_after_release"] {
			t.Fatalf("%v", tr.Violations())
		}
	})
	t.Run("reuse with outstanding reference", func(t *testing.T) {
		tr := NewTracker()
		r := tr.RegionCreate("p", "x:1")
		a := make([]byte, 16)
		tr.RegionAllocate(r, "x:2", "x:2", a)
		tr.RegionEscape(r, "x:3", "global", a)
		tr.RegionReset(r, "x:4")
		if !codes(tr)["region_reuse_outstanding_reference"] {
			t.Fatalf("%v", tr.Violations())
		}
	})
	t.Run("dropped alias is fine", func(t *testing.T) {
		tr := NewTracker()
		r := tr.RegionCreate("p", "x:1")
		a := make([]byte, 16)
		tr.RegionAllocate(r, "x:2", "x:2", a)
		tr.RegionEscape(r, "x:3", "global", a)
		tr.RegionDropAlias(r, a)
		tr.RegionReset(r, "x:4")
		if len(tr.Violations()) != 0 {
			t.Fatalf("%v", tr.Violations())
		}
	})
	t.Run("incorrect membership", func(t *testing.T) {
		tr := NewTracker()
		r1 := tr.RegionCreate("p", "x:1")
		r2 := tr.RegionCreate("p", "x:1")
		a := make([]byte, 16)
		tr.RegionAllocate(r1, "x:2", "x:2", a)
		tr.RegionAccess(r2, a, "x:3")
		tr.RegionAllocate(r2, "x:2", "x:4", a)
		c := make([]byte, 8)
		tr.Allocate("x:5", "x:5", c)
		tr.RegionBorrow(r1, "x:5", c)
		tr.RegionAllocate(r1, "x:6", "x:6", c)
		if n := 0; !codes(tr)["region_incorrect_membership"] {
			t.Fatalf("%d %v", n, tr.Violations())
		}
		if len(tr.Violations()) < 3 {
			t.Fatalf("each wrong membership must be reported: %+v", tr.Violations())
		}
	})
	t.Run("duplicate release", func(t *testing.T) {
		tr := NewTracker()
		r := tr.RegionCreate("p", "x:1")
		tr.RegionRelease(r, "x:2")
		tr.RegionRelease(r, "x:3")
		if !codes(tr)["region_duplicate_release"] {
			t.Fatalf("%v", tr.Violations())
		}
	})
	t.Run("unbounded accumulation", func(t *testing.T) {
		tr := NewTracker()
		tr.SetRegionLimit(4)
		for i := 0; i < 6; i++ {
			tr.RegionCreate("p", "x:1")
		}
		if !codes(tr)["region_accumulation"] {
			t.Fatalf("%v", tr.Violations())
		}
		tr.Finish()
		if !codes(tr)["region_outstanding"] {
			t.Fatal("unreleased regions must be reported at exit")
		}
	})
	t.Run("released regions do not accumulate", func(t *testing.T) {
		tr := NewTracker()
		tr.SetRegionLimit(2)
		for i := 0; i < 50; i++ {
			tr.RegionRelease(tr.RegionCreate("p", "x:1"), "x:2")
		}
		if len(tr.Violations()) != 0 {
			t.Fatalf("%v", tr.Violations())
		}
	})
}

func TestRegionEventsCarryIdentityAndGeneration(t *testing.T) {
	tr := NewTracker()
	r := tr.RegionCreate("p", "x:1")
	a := make([]byte, 4)
	tr.RegionAllocate(r, "x:2", "x:2", a)
	tr.RegionReset(r, "x:3")
	tr.RegionRelease(r, "x:4")
	var kinds []string
	for _, e := range tr.Events() {
		if len(e.Kind) > 6 && e.Kind[:6] == "region" {
			kinds = append(kinds, e.Kind)
			if e.ObjectID != r.ID {
				t.Fatalf("region events carry the region identity: %+v", e)
			}
		}
	}
	want := []string{"region_create", "region_allocate", "region_reset", "region_release"}
	if len(kinds) != len(want) {
		t.Fatalf("%v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("%v", kinds)
		}
	}
}

func TestMappedSitesGetAutomaticRegionGenerations(t *testing.T) {
	tr := NewTracker()
	tr.MapRegion("s1", "plan")
	tr.MapRegion("s2", "plan")
	for gen := 0; gen < 3; gen++ {
		a := make([]byte, 8)
		b := make([]byte, 8)
		tr.Allocate("s1", "p:1", a)
		tr.Allocate("s2", "p:2", b)
		tr.LoadValue(a, "p:3")
		tr.LoadValue(b, "p:4")
		tr.ReleaseValue(a, "p:5")
		tr.ReleaseValue(b, "p:5")
	}
	if v := tr.Violations(); len(v) != 0 {
		t.Fatalf("%+v", v)
	}
	tr.Finish()
	if v := tr.Violations(); len(v) != 0 {
		t.Fatalf("a region whose generation ended must not be outstanding: %+v", v)
	}
	resets := 0
	for _, e := range tr.Events() {
		if e.Kind == "region_reset" {
			resets++
		}
	}
	if resets != 2 {
		t.Fatalf("three generations expected, resets=%d", resets)
	}
	// A stale reference to the previous generation is caught.
	tr2 := NewTracker()
	tr2.MapRegion("s1", "plan")
	x := make([]byte, 8)
	tr2.Allocate("s1", "p:1", x)
	tr2.ReleaseValue(x, "p:2")
	y := make([]byte, 8)
	tr2.Allocate("s1", "p:3", y)
	tr2.LoadValue(x, "p:4")
	if !codes(tr2)["region_access_after_release"] {
		t.Fatalf("%+v", tr2.Violations())
	}
}
