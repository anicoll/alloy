package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anicoll/alloy/target"
)

type server struct {
	out  io.Writer
	docs map[string][]byte // open buffers, by absolute path
	// analyses of open files, dropped whenever any buffer changes
	cache    map[string]*index
	dirty    map[string]bool // open files whose diagnostics are out of date
	stdDir   string          // where the std sources are written for go to definition
	shutdown bool
	tgt      target.Target
}

// Serve answers requests from in until "exit" or the end of the input,
// for the host target.
func Serve(in io.Reader, out io.Writer) error {
	return ServeFor(in, out, target.Host())
}

// ServeFor is Serve for one target.
func ServeFor(in io.Reader, out io.Writer, tgt target.Target) error {
	s := &server{out: out, docs: map[string][]byte{}, cache: map[string]*index{}, dirty: map[string]bool{}, tgt: tgt}
	type read struct {
		body []byte
		err  error
	}
	queue := make(chan read, 256)
	go func() {
		r := bufio.NewReaderSize(in, 1<<16)
		for {
			b, err := readFrame(r)
			queue <- read{b, err}
			if err != nil && err != errBadFrame {
				return
			}
		}
	}()
	for {
		var m read
		select {
		case m = <-queue:
		default:
			// Nothing is waiting: now the diagnostics are worth working out.
			s.publish()
			m = <-queue
		}
		switch {
		case m.err == errBadFrame:
			s.reply(nil, nil, &rpcError{codeParse, "bad message header"})
			continue
		case m.err == io.EOF:
			s.publish()
			return nil
		case m.err != nil:
			return m.err
		}
		var msg message
		if err := json.Unmarshal(m.body, &msg); err != nil {
			s.reply(nil, nil, &rpcError{codeParse, "message is not JSON: " + err.Error()})
			continue
		}
		if msg.Method == "exit" {
			return nil
		}
		if msg.Method == "" {
			if msg.ID == nil {
				s.reply(nil, nil, &rpcError{codeInvalidRequest, "no method"})
			}
			continue // a response; the server asks nothing
		}
		result, err := s.handle(msg.Method, msg.Params)
		if msg.ID == nil {
			continue // a notification gets no answer
		}
		s.reply(msg.ID, result, err)
	}
}

func (s *server) reply(id json.RawMessage, result any, err error) {
	if id == nil {
		id = json.RawMessage("null")
	}
	m := map[string]any{"jsonrpc": "2.0", "id": id}
	if err != nil {
		e, ok := err.(*rpcError)
		if !ok {
			e = &rpcError{codeInternal, err.Error()}
		}
		m["error"] = e
	} else {
		m["result"] = result
	}
	writeFrame(s.out, m)
}

func (s *server) notify(method string, params any) {
	writeFrame(s.out, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"` // UTF-16 units
}

type textRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string    `json:"uri"`
	Range textRange `json:"range"`
}

type textDocument struct {
	URI  string `json:"uri"`
	Text string `json:"text"`
}

type docParams struct {
	TextDocument textDocument `json:"textDocument"`
	Position     position     `json:"position"`
	NewName      string       `json:"newName"`
	Context      struct {
		IncludeDeclaration bool `json:"includeDeclaration"`
	} `json:"context"`
	ContentChanges []struct {
		Range *textRange `json:"range"`
		Text  string     `json:"text"`
	} `json:"contentChanges"`
}

func pathOf(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Path == "" {
		return "", &rpcError{codeBadParams, fmt.Sprintf("not a file URI: %q", uri)}
	}
	return filepath.Clean(filepath.FromSlash(u.Path)), nil
}

func uriOf(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func (s *server) handle(method string, raw json.RawMessage) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &rpcError{codeInternal, fmt.Sprintf("%s: %v", method, r)}
		}
	}()
	switch method {
	case "initialize":
		return map[string]any{
			"serverInfo": map[string]any{"name": "alloyc lsp"},
			"capabilities": map[string]any{
				"textDocumentSync":           map[string]any{"openClose": true, "change": 1},
				"hoverProvider":              true,
				"definitionProvider":         true,
				"referencesProvider":         true,
				"documentSymbolProvider":     true,
				"documentFormattingProvider": true,
				"renameProvider":             map[string]any{"prepareProvider": true},
				"completionProvider":         map[string]any{"triggerCharacters": []string{"."}},
				"signatureHelpProvider":      map[string]any{"triggerCharacters": []string{"(", ","}},
			},
		}, nil
	case "shutdown":
		s.shutdown = true
		return nil, nil
	case "initialized", "textDocument/didSave", "$/cancelRequest", "$/setTrace", "workspace/didChangeConfiguration", "workspace/didChangeWatchedFiles":
		return nil, nil
	}
	if !strings.HasPrefix(method, "textDocument/") {
		return nil, &rpcError{codeNoMethod, "unknown method " + method}
	}
	var p docParams
	if len(raw) == 0 {
		return nil, &rpcError{codeBadParams, method + " needs params"}
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcError{codeBadParams, err.Error()}
	}
	path, err := pathOf(p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	switch method {
	case "textDocument/didOpen":
		s.change(path, []byte(p.TextDocument.Text))
		return nil, nil
	case "textDocument/didChange":
		if n := len(p.ContentChanges); n > 0 {
			// Full synchronisation was asked for, so each change is the text.
			if p.ContentChanges[n-1].Range == nil {
				s.change(path, []byte(p.ContentChanges[n-1].Text))
			}
		}
		return nil, nil
	case "textDocument/didClose":
		delete(s.docs, path)
		delete(s.dirty, path)
		s.cache = map[string]*index{}
		s.notify("textDocument/publishDiagnostics", map[string]any{"uri": uriOf(path), "diagnostics": []any{}})
		return nil, nil
	case "textDocument/hover":
		return s.hover(path, p.Position)
	case "textDocument/definition":
		return s.definition(path, p.Position)
	case "textDocument/references":
		return s.references(path, p.Position, p.Context.IncludeDeclaration)
	case "textDocument/documentSymbol":
		return s.symbols(path)
	case "textDocument/completion":
		return s.completion(path, p.Position)
	case "textDocument/signatureHelp":
		return s.signatureHelp(path, p.Position)
	case "textDocument/prepareRename":
		return s.prepareRename(path, p.Position)
	case "textDocument/rename":
		return s.rename(path, p.Position, p.NewName)
	case "textDocument/formatting":
		return s.formatting(path)
	}
	return nil, &rpcError{codeNoMethod, "unknown method " + method}
}

func (s *server) change(path string, text []byte) {
	s.docs[path] = text
	s.cache = map[string]*index{}
	// A file can be part of another's package, so all of them are checked.
	for p := range s.docs {
		s.dirty[p] = true
	}
}

func (s *server) text(path string) ([]byte, error) {
	if b, ok := s.docs[path]; ok {
		return b, nil
	}
	return os.ReadFile(path)
}

func (s *server) index(path string) *index {
	if x := s.cache[path]; x != nil {
		return x
	}
	x := newIndexFor(path, s.docs, s.tgt)
	s.cache[path] = x
	return x
}

func (s *server) publish() {
	var paths []string
	for p := range s.dirty {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	s.dirty = map[string]bool{}
	for _, path := range paths {
		s.notify("textDocument/publishDiagnostics", map[string]any{"uri": uriOf(path), "diagnostics": s.index(path).diagnostics(path)})
	}
}
