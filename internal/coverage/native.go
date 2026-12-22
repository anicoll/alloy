package coverage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
)

type nativeSite struct {
	status     string
	sourceHash string
}

// nativePlanStatus reads the plan_sites of a `golife run -shadow=native
// -plan=reclaim -format=json` report. An allocation ID listed twice is
// ambiguous and is dropped.
func nativePlanStatus(path string) (map[string]nativeSite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		PlanSites []struct {
			AllocationID string `json:"allocation_id"`
			Native       string `json:"native"`
			SourceSHA256 string `json:"source_sha256"`
		} `json:"plan_sites"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("native plan report %s: %w", path, err)
	}
	out := map[string]nativeSite{}
	listed := map[string]int{}
	for _, s := range doc.PlanSites {
		listed[s.AllocationID]++
		out[s.AllocationID] = nativeSite{s.Native, s.SourceSHA256}
	}
	for id, n := range listed {
		if n > 1 {
			delete(out, id)
		}
	}
	return out, nil
}

// joinNativePlans returns the native status of each allocation, by the
// analyser's own ID. A report naming that ID exactly is taken as is. A
// module-relative ID, relative to the allocation's own module, is credited
// only when the report ran the same source, and never when two allocations
// share it. Anything else gets no evidence.
func joinNativePlans(ctx *analysis.Context, native map[string]nativeSite) map[string]string {
	out := map[string]string{}
	relative := map[string]string{} // analyser ID -> module-relative ID
	uses := map[string]int{}
	pkgOf := map[string]string{}
	roots := map[string]string{} // source directory -> module root
	for _, s := range ctx.AllocSites() {
		dir := filepath.Dir(s.Key.File)
		if _, ok := roots[dir]; !ok {
			roots[dir] = load.ModuleRoot(dir)
		}
		id := publish.Relative(s.ID, roots[dir])
		relative[s.ID], pkgOf[s.ID] = id, s.Key.Package
		uses[id]++
	}
	hashes := map[string]string{}
	for id, rel := range relative {
		if site, ok := native[id]; ok {
			out[id] = site.status
			continue
		}
		site, ok := native[rel]
		if !ok || uses[rel] != 1 || site.sourceHash == "" {
			continue
		}
		pkg := pkgOf[id]
		if _, ok := hashes[pkg]; !ok {
			hashes[pkg] = ctx.Prog.SourceHash(pkg)
		}
		if site.sourceHash == hashes[pkg] {
			out[id] = site.status
		}
	}
	return out
}
