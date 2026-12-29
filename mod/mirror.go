package mod

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// A mirror holds one zip per module version, so a version can still be
// fetched when its repository is gone. ALLOY_MIRROR names its base URL, and
// it is read only when an exact version is asked for: nothing else can be
// answered from it.
//
// mirrorBase parses ALLOY_MIRROR. The second result is false when it is not
// set, in which case fetching is exactly as it was without a mirror.
func mirrorBase() (string, bool, error) {
	raw := os.Getenv("ALLOY_MIRROR")
	if raw == "" {
		return "", false, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: %w", raw, err)
	}
	if u.User != nil {
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: it must not have user information", raw)
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: it must not have a query", raw)
	}
	if u.Fragment != "" {
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: it must not have a fragment", raw)
	}
	if u.Host == "" {
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: it must have a host", raw)
	}
	switch scheme := strings.ToLower(u.Scheme); scheme {
	case "https":
	case "http":
		if !loopback(u.Hostname()) {
			return "", true, fmt.Errorf("ALLOY_MIRROR %q: the scheme must be https, or http on this machine", raw)
		}
	default:
		return "", true, fmt.Errorf("ALLOY_MIRROR %q: the scheme must be https, or http on this machine", raw)
	}
	return strings.TrimSuffix(raw, "/"), true, nil
}

// loopback reports whether host is this machine: localhost, 127.0.0.0/8 or
// ::1, which is where a mirror on a test machine is served from.
func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// fromMirror fetches path at version, an exact version, from the mirror at
// base: <base>/<escaped>@<version>.zip. A mirror is hostile until proven
// otherwise, so its zip gets the same limits as a repository's files: see
// files in git.go.
func (g *fetcher) fromMirror(base, path, version string) (*found, error) {
	where := base + "/" + escapedName(path, version) + ".zip"
	req, err := http.NewRequestWithContext(g.ctx, http.MethodGet, where, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: not found", where)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", where, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	if len(data) > 2*maxBytes {
		return nil, fmt.Errorf("%s: larger than %d MiB", where, (2*maxBytes)>>20)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%s: not a zip file: %w", where, err)
	}
	nested := map[string]bool{}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if dir, ok := strings.CutSuffix(f.Name, "/"+FileName); ok {
			nested[dir] = true
		}
	}
	seen := map[string]bool{}
	var kept []*zip.File
	var names []string
	for _, f := range z.File {
		if f.FileInfo().IsDir() || below(f.Name, nested) {
			continue
		}
		if seen[f.Name] {
			return nil, fmt.Errorf("%s: %q is in it twice", where, f.Name)
		}
		seen[f.Name] = true
		if mode := f.FileHeader.Mode(); !mode.IsRegular() {
			if mode&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s: %q is a symbolic link, which a module can't hold", where, f.Name)
			}
			return nil, fmt.Errorf("%s: %q is not a plain file", where, f.Name)
		}
		kept = append(kept, f)
		names = append(names, f.Name)
		if len(kept) > maxFiles {
			return nil, fmt.Errorf("%s: the module is larger than %d files or %d MiB", where, maxFiles, maxBytes>>20)
		}
	}
	if err := checkNames(names); err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	var files []blob
	var total int64
	for _, f := range kept {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %q: %w", where, f.Name, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, int64(maxBytes)-total+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %q: %w", where, f.Name, err)
		}
		if int64(len(data)) > int64(maxBytes)-total {
			return nil, fmt.Errorf("%s: the module is larger than %d files or %d MiB", where, maxFiles, maxBytes>>20)
		}
		total += int64(len(data))
		files = append(files, blob{f.Name, data})
	}
	return finish(path, version, files)
}
