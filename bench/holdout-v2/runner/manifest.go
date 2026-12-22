package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

// frozenManifestSHA256 is bench/holdout-v2/manifest.json as frozen with the
// corpus. No other manifest can give evidence.
const frozenManifestSHA256 = "2dfb70749e6f9d75755f6197beee6592b5a12c96721ff8df10c7e35ed6f9fdc1"

// Manifest is the part of manifest.json the runner acts on.
type Manifest struct {
	Holdout string `json:"holdout"`
	Build   struct {
		Env   map[string]string `json:"env"`
		Flags []string          `json:"flags"`
	} `json:"build"`
	Workloads []Workload `json:"workloads"`

	SHA256 string `json:"-"`
}

// Workload is one manifest entry.
type Workload struct {
	Name         string   `json:"name"`
	Dir          string   `json:"dir"`
	Upstream     *Module  `json:"upstream,omitempty"`
	Dependencies []Module `json:"dependencies"`
	Targets      []string `json:"transformation_targets"`
	Ops          int      `json:"ops"`
	Warmup       int      `json:"warmup"`
	Checksum     string   `json:"expected_checksum"`
	Datasets     []struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"datasets"`
}

// Module is a pinned upstream module.
type Module struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	GoSum   string `json:"go_sum"`
}

// LoadManifest reads and hashes a manifest.
func LoadManifest(path string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := new(Manifest)
	if err := json.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(m.Workloads) == 0 {
		return nil, fmt.Errorf("%s: no workloads", path)
	}
	sum := sha256.Sum256(b)
	m.SHA256 = hex.EncodeToString(sum[:])
	return m, nil
}

// targetModules returns the pinned modules that contain a target package.
func (w Workload) targetModules() []Module {
	var mods []Module
	all := w.Dependencies
	if w.Upstream != nil {
		all = append([]Module{*w.Upstream}, all...)
	}
	for _, m := range all {
		for _, t := range w.Targets {
			if t == m.Module || strings.HasPrefix(t, m.Module+"/") {
				mods = append(mods, m)
				break
			}
		}
	}
	return mods
}

// copyTree copies regular files, making every copy writable.
func copyTree(dst, src string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

// checkSum compares a module directory with its go.sum hash.
func checkSum(dir string, m Module) error {
	got, err := dirhash.HashDir(dir, m.Module+"@"+m.Version, dirhash.Hash1)
	if err != nil {
		return err
	}
	if got != m.GoSum {
		return fmt.Errorf("%s@%s: hash %s, manifest %s", m.Module, m.Version, got, m.GoSum)
	}
	return nil
}

// prepare lays out root/harness, root/<name> and root/mods/* for one
// workload, with each target module copied from the module cache, checked
// and selected by a replace directive. It returns the workload directory and
// the copied module directories.
func prepare(root, manifestDir, harness string, w Workload, env []string) (string, map[string]string, error) {
	work := filepath.Join(root, w.Name)
	if err := copyTree(work, filepath.Join(manifestDir, filepath.Base(w.Dir))); err != nil {
		return "", nil, err
	}
	if err := copyTree(filepath.Join(root, "harness"), harness); err != nil {
		return "", nil, err
	}
	for _, d := range w.Datasets {
		b, err := os.ReadFile(filepath.Join(work, d.Path))
		if err != nil {
			return "", nil, err
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != d.SHA256 {
			return "", nil, fmt.Errorf("%s: dataset %s does not match the manifest hash", w.Name, d.Path)
		}
	}
	mods := map[string]string{}
	for _, m := range w.targetModules() {
		cmd := exec.Command("go", "mod", "download", "-json", m.Module+"@"+m.Version)
		cmd.Dir, cmd.Env = work, env
		out, err := cmd.Output()
		if err != nil {
			return "", nil, fmt.Errorf("go mod download %s: %w: %s", m.Module, err, out)
		}
		var info struct{ Dir string }
		if err := json.Unmarshal(out, &info); err != nil {
			return "", nil, err
		}
		dst := filepath.Join(root, "mods", w.Name, filepath.FromSlash(m.Module))
		if err := copyTree(dst, info.Dir); err != nil {
			return "", nil, err
		}
		if err := checkSum(dst, m); err != nil {
			return "", nil, err
		}
		edit := exec.Command("go", "mod", "edit", "-replace="+m.Module+"@"+m.Version+"="+dst)
		edit.Dir, edit.Env = work, env
		if out, err := edit.CombinedOutput(); err != nil {
			return "", nil, fmt.Errorf("go mod edit: %w: %s", err, out)
		}
		mods[m.Module] = dst
	}
	return work, mods, nil
}
