package main

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type appendsOut struct {
	Summary struct {
		Appends     int
		InPlace     int `json:"in_place"`
		Replaces    int
		MayReplace  int `json:"may_replace"`
		LoopCarried int `json:"loop_carried_generations"`
	}
	Sites []struct {
		Function string
		Class    string
		Facts    []string
		Eligible []string `json:"eligible_strategies"`
	}
}

func TestAppendsCommandReportsGenerations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "appendgen")
	out, err := exec.Command(bin, "appends", "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatalf("golife appends: %v", err)
	}
	var rep appendsOut
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if rep.Summary.Appends != len(rep.Sites) || rep.Summary.Appends == 0 {
		t.Fatalf("summary does not match the sites: %+v", rep.Summary)
	}
	if rep.Summary.InPlace+rep.Summary.Replaces+rep.Summary.MayReplace != rep.Summary.Appends {
		t.Errorf("every append must have exactly one class: %+v", rep.Summary)
	}
	if rep.Summary.LoopCarried == 0 {
		t.Error("the loop accumulators must produce loop-carried generations")
	}
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, ".loopAccumulate") {
			found := false
			for _, e := range s.Eligible {
				found = found || e == "growth_reuse"
			}
			if !found {
				t.Errorf("the documented positive candidate lost its growth_reuse eligibility: %+v", s)
			}
		}
	}

	text, err := exec.Command(bin, "appends", "-dir", dir, ".").Output()
	if err != nil || !strings.Contains(string(text), "golife appends:") || !strings.Contains(string(text), "surviving alias:") {
		t.Fatalf("text report incomplete (%v):\n%s", err, text)
	}
}

func TestAppendsCommandRejectsBadFormat(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	if _, err := exec.Command(buildGolife(t), "appends", "-format=xml").CombinedOutput(); err == nil {
		t.Fatal("an unknown -format must be rejected")
	}
}
