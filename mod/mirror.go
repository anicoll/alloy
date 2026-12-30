package mod

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// A mirror holds one zip per module version, so a version can still be
// fetched when its repository is gone. ALLOY_MIRROR names its base URL, and
// it is read only when an exact version is asked for: nothing else can be
// answered from it.
//
// mirrorBase parses ALLOY_MIRROR. It is empty when that is not set, in which
// case fetching is exactly as it was without a mirror. The errors leave out the
// value, which can hold a password or a token.
func mirrorBase() (string, error) {
	raw := os.Getenv("ALLOY_MIRROR")
	if raw == "" {
		return "", nil
	}
	fail := func(problem string) (string, error) {
		return "", errors.New("ALLOY_MIRROR " + problem)
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return fail("is not a valid URL")
	case u.User != nil:
		return fail("must not have a user name or password")
	case u.RawQuery != "" || u.ForceQuery:
		return fail("must not have a query")
	case strings.Contains(raw, "#"):
		return fail("must not have a fragment")
	case u.Hostname() == "":
		return fail("must be a URL with a host, such as https://mirrors.example.com/alloy")
	case !safeScheme(u):
		return fail("must be an https URL, or http on this machine")
	}
	return strings.TrimSuffix(raw, "/"), nil
}

// safeScheme reports whether nobody on the network can change what u answers.
func safeScheme(u *url.URL) bool {
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		return loopback(u.Hostname())
	}
	return false
}

// mirrorClient follows a redirect only where ALLOY_MIRROR itself could point,
// and never from https to http: the first download of a module is compared with
// nothing, so whoever could change it on the way would be trusted for good.
var mirrorClient = &http.Client{CheckRedirect: func(to *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	from := via[len(via)-1].URL
	if !safeScheme(to.URL) || from.Scheme == "https" && to.URL.Scheme != "https" {
		return fmt.Errorf("it redirects to %s://%s, which is not https", to.URL.Scheme, to.URL.Host)
	}
	return nil
}}

// A mirror that sends less than mirrorBytes in mirrorTime is given up, and so is
// one that has used half of the time of the whole command: the repository needs
// the rest. They are variables for tests.
var (
	mirrorTime        = 30 * time.Second
	mirrorBytes int64 = 30000
)

// errNotFound is that a mirror doesn't have a version, which is nothing to
// warn about.
var errNotFound = errors.New("not found")

// errUnreachable is that a mirror didn't answer, or not to the end. It isn't
// asked again by the same command.
var errUnreachable = errors.New("no answer")

// mirrorFile reads the file at where. The time limit starts again with every
// mirrorBytes, so that a large module on a slow line still arrives, and covers
// the connection and all redirects. The errors don't show the URL: its path can
// hold a token.
func (g *fetcher) mirrorFile(where string) ([]byte, error) {
	ctx, cancel := context.WithCancelCause(g.ctx)
	defer cancel(nil)
	slow := time.AfterFunc(mirrorTime, func() {
		cancel(fmt.Errorf("it sent less than %d bytes in %s", mirrorBytes, mirrorTime))
	})
	defer slow.Stop()
	late := time.AfterFunc(g.mirrorLeft, func() {
		cancel(fmt.Errorf("it took more than %s in all", fetchTime/2))
	})
	start := time.Now()
	defer func() {
		late.Stop()
		g.mirrorLeft -= time.Since(start)
	}()
	unreachable := func(err error) error {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return fmt.Errorf("%w: %s", errUnreachable, printable(err.Error()))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, where, nil)
	if err != nil {
		return nil, errors.New("the module has no URL there")
	}
	resp, err := mirrorClient.Do(req)
	if err != nil {
		if e := (*url.Error)(nil); errors.As(err, &e) {
			err = e.Err // without the URL
		}
		if strings.HasPrefix(err.Error(), "failed to parse Location header") {
			err = errors.New("it redirects to something that isn't a URL")
		}
		return nil, unreachable(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("it answered " + printable(resp.Status))
	}
	var data bytes.Buffer
	for limit := int64(2*maxBytes + 1); limit > 0; {
		n, err := io.CopyN(&data, resp.Body, min(mirrorBytes, limit))
		limit -= n
		if err == io.EOF {
			return data.Bytes(), nil
		}
		if err != nil {
			return nil, unreachable(err)
		}
		slow.Reset(mirrorTime)
	}
	return nil, fmt.Errorf("the zip is larger than %d MiB", (2*maxBytes)>>20)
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
	data, err := g.mirrorFile(base + "/" + escapedName(path, version) + ".zip")
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a zip file: %w", err)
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
			return nil, fmt.Errorf("%q is in it twice", f.Name)
		}
		seen[f.Name] = true
		if mode := f.FileHeader.Mode(); !mode.IsRegular() {
			if mode&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%q is a symbolic link, which a module can't hold", f.Name)
			}
			return nil, fmt.Errorf("%q is not a plain file", f.Name)
		}
		kept = append(kept, f)
		names = append(names, f.Name)
		if len(kept) > maxFiles {
			return nil, fmt.Errorf("the module is larger than %d files or %d MiB", maxFiles, maxBytes>>20)
		}
	}
	if err := checkNames(names); err != nil {
		return nil, err
	}
	var files []blob
	var total int64
	for _, f := range kept {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%q: %w", f.Name, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, int64(maxBytes)-total+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%q: %w", f.Name, err)
		}
		if int64(len(data)) > int64(maxBytes)-total {
			return nil, fmt.Errorf("the module is larger than %d files or %d MiB", maxFiles, maxBytes>>20)
		}
		total += int64(len(data))
		files = append(files, blob{f.Name, data})
	}
	m, err := finish(path, version, files)
	if err != nil {
		return nil, err
	}
	m.mirrored = true
	return m, nil
}
