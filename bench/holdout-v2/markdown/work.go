package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"

	"holdoutv2/harness"
)

var spec = harness.Spec{Name: "markdown", Data: "testdata/corpus.md", Ops: 4000, Warmup: 400, Load: load}

// documentBreak separates the documents inside the corpus file.
const documentBreak = "\n<!-- holdout-document-break -->\n"

// renderer converts documents to HTML, as a static site generator or a
// documentation server does.
type renderer struct {
	docs [][]byte
	md   goldmark.Markdown

	hand bool
	buf  bytes.Buffer
}

func load(mode, data string) (harness.Workload, error) {
	raw, err := os.ReadFile(filepath.Clean(data))
	if err != nil {
		return nil, err
	}
	return &renderer{
		docs: bytes.Split(raw, []byte(documentBreak)),
		md: goldmark.New(
			goldmark.WithExtensions(extension.GFM),
			goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		),
		hand: mode == "hand",
	}, nil
}

func (r *renderer) Inputs() int { return len(r.docs) }

func (r *renderer) Op(i int, w io.Writer) error {
	if r.hand {
		r.buf.Reset()
		if err := r.md.Convert(r.docs[i], &r.buf); err != nil {
			return err
		}
		_, err := w.Write(r.buf.Bytes())
		return err
	}
	var buf bytes.Buffer
	if err := r.md.Convert(r.docs[i], &buf); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}
