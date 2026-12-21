package depclass_test

import (
	"testing"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/depclass"
)

func TestReportPartitionsAttributedAllocationAndKeepsObjectsAndBytesApart(t *testing.T) {
	attr := &attribution.Report{
		Total: attribution.Cost{Objects: 100, Bytes: 1000},
		ByClass: []attribution.Group{
			{Key: attribution.ClassApplication, Objects: 10, Bytes: 100},
			{Key: attribution.ClassThirdParty, Objects: 60, Bytes: 600},
			{Key: attribution.ClassStdlib, Objects: 20, Bytes: 200},
			{Key: attribution.ClassRuntime, Objects: 10, Bytes: 100},
		},
	}
	cov := &coverage.Report{SiteAttributions: []coverage.SiteAttribution{
		{ID: "a", Category: coverage.CategoryTransformed, Objects: 10, Bytes: 100},
		{ID: "b", Category: coverage.CategoryCandidate, Objects: 5, Bytes: 50},
		{ID: "c", Category: coverage.CategoryUnknown, Objects: 30, Bytes: 300},
		{ID: "d", Category: coverage.CategoryUnknown, Objects: 15, Bytes: 150},
		{ID: "e", Category: coverage.CategoryUnknown, Objects: 8, Bytes: 80},
		{ID: "zero", Category: coverage.CategoryUnknown},
	}}
	classes := []depclass.SiteClass{
		{ID: "a", Class: depclass.Application},
		{ID: "b", Class: depclass.DependencyTransformable, CheckerAccepted: true},
		{ID: "c", Class: depclass.CallerTransformable, Bounded: true},
		{ID: "d", Class: depclass.ContractDependent},
		{ID: "e", Class: depclass.NonTransformable},
		{ID: "zero", Class: depclass.NonTransformable},
	}
	r := depclass.BuildReport(attr, cov, classes, 0)

	if r.Attributed != (depclass.Cost{Objects: 68, Bytes: 680}) {
		t.Errorf("attributed = %+v", r.Attributed)
	}
	want := map[string]depclass.Cost{
		depclass.RungTransformed: {Objects: 10, Bytes: 100},
		depclass.RungEligible:    {Objects: 5, Bytes: 50},
		depclass.RungLifetime:    {Objects: 30, Bytes: 300},
		depclass.RungContract:    {Objects: 15, Bytes: 150},
		depclass.RungUnsupported: {Objects: 8, Bytes: 80},
	}
	var sum depclass.Cost
	for rung, c := range want {
		if r.Ladder[rung] != c {
			t.Errorf("rung %s = %+v, want %+v", rung, r.Ladder[rung], c)
		}
		sum.Objects += r.Ladder[rung].Objects
		sum.Bytes += r.Ladder[rung].Bytes
	}
	if sum != r.Attributed {
		t.Errorf("ladder sums to %+v, attributed %+v", sum, r.Attributed)
	}
	// 900 source bytes (100+600+200) minus 680 attributed.
	if r.Unmatched != (depclass.Cost{Objects: 22, Bytes: 220}) {
		t.Errorf("unmatched = %+v", r.Unmatched)
	}
	if r.ByClass[depclass.CallerTransformable].Bytes != 300 || r.ByClass[depclass.DependencyTransformable].Bytes != 50 {
		t.Errorf("by class = %+v", r.ByClass)
	}
	if r.ByClassSites[depclass.NonTransformable] != 2 {
		t.Errorf("sites by class = %v", r.ByClassSites)
	}
}

func TestContractConditionalSitesNeverCountAsUnconditionallyEligible(t *testing.T) {
	attr := &attribution.Report{Total: attribution.Cost{Objects: 4, Bytes: 40}}
	cov := &coverage.Report{SiteAttributions: []coverage.SiteAttribution{
		{ID: "x", Category: coverage.CategoryCandidate, Objects: 2, Bytes: 20},
		{ID: "y", Category: coverage.CategoryCandidate, Objects: 2, Bytes: 20},
	}}
	classes := []depclass.SiteClass{
		{ID: "x", Class: depclass.DependencyTransformable, CheckerAccepted: true, ConditionalOn: []string{"io.ReadFull arg1 [trusted_contract]"}},
		{ID: "y", Class: depclass.DependencyTransformable, CheckerAccepted: true},
	}
	r := depclass.BuildReport(attr, cov, classes, 0)
	if r.Ladder[depclass.RungContract].Bytes != 20 || r.Ladder[depclass.RungEligible].Bytes != 20 {
		t.Errorf("ladder = %+v, want one site at each of contract and eligible", r.Ladder)
	}
}
