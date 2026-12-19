// Package contract holds explicit external behavioural assumptions about
// functions whose bodies are not analysed (issue #45 §4). A contract is
// never inferred from a function's name: it comes from a file the user
// accepted, or from the audited tables in internal/summary when the user
// asks for them. Every use is recorded with its evidence class, so results
// that rest on a contract stay identifiable and conditional.
package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/anicoll/alloy/internal/summary"
)

// Effect is what a contract says a call does to one argument.
type Effect struct {
	Read        bool             `json:"read,omitempty"`
	Write       bool             `json:"write,omitempty"`
	Retain      bool             `json:"retain,omitempty"`
	ReturnAlias bool             `json:"return_alias,omitempty"`
	Evidence    summary.Evidence `json:"evidence"`
	Source      string           `json:"source,omitempty"`
}

// NonRetaining reports whether the contract lets the caller keep ownership:
// the argument is neither retained nor returned.
func (e Effect) NonRetaining() bool { return !e.Retain && !e.ReturnAlias }

// Entry is one function's contract in a contract file.
type Entry struct {
	// Function is the SSA name, for example "io.ReadFull" or
	// "(*bytes.Buffer).Write".
	Function string `json:"function"`
	// Params maps an argument index (as a string) to its effect.
	Params map[string]Effect `json:"params"`
	// Source says why the contract is believed: documentation, an audit.
	Source string `json:"source"`
}

// File is the contract file format.
type File struct {
	// Name labels the configuration in reports.
	Name      string  `json:"name"`
	Contracts []Entry `json:"contracts"`
}

// Set is the contract configuration in force for a run.
type Set struct {
	name    string
	id      string
	builtin bool
	entries map[string]map[int]Effect
}

// Load reads and validates a contract file. Every effect is recorded as a
// trusted contract regardless of what the file claims: a file can only
// supply assumptions, never proofs.
func Load(path string) (*Set, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("contract file %s: %w", path, err)
	}
	s := &Set{name: f.Name, entries: map[string]map[int]Effect{}}
	if s.name == "" {
		s.name = path
	}
	for _, e := range f.Contracts {
		if e.Function == "" {
			return nil, fmt.Errorf("contract file %s: entry without a function", path)
		}
		if e.Source == "" {
			return nil, fmt.Errorf("contract file %s: %s: a contract must say where its assumption comes from", path, e.Function)
		}
		m := map[int]Effect{}
		for k, eff := range e.Params {
			var idx int
			if _, err := fmt.Sscanf(k, "%d", &idx); err != nil || idx < 0 {
				return nil, fmt.Errorf("contract file %s: %s: bad parameter index %q", path, e.Function, k)
			}
			eff.Evidence = summary.EvidenceTrustedContract
			eff.Source = e.Source
			m[idx] = eff
		}
		s.entries[e.Function] = m
	}
	canon, _ := json.Marshal(s.entries)
	sum := sha256.Sum256(canon)
	s.id = "file:" + hex.EncodeToString(sum[:8])
	return s, nil
}

// Builtin returns the audited function summaries and documented io
// contracts from internal/summary, each keeping its own evidence class.
func Builtin() *Set {
	return &Set{name: "builtin", id: "builtin:" + summary.TableDigest(), builtin: true}
}

// Name labels the configuration.
func (s *Set) Name() string { return s.name }

// ID identifies the configuration; it is part of every summary cache key,
// so results computed under different contracts never mix.
func (s *Set) ID() string {
	if s == nil {
		return ""
	}
	return s.id
}

// Lookup returns the contract for argument idx of the named function.
func (s *Set) Lookup(function string, idx int) (Effect, bool) {
	if s == nil {
		return Effect{}, false
	}
	if s.builtin {
		if pe, ok := summary.Contract(function, idx); ok {
			return fromParam(pe), true
		}
		if pe, ok := summary.Package(function); ok {
			return fromParam(pe), true
		}
		return Effect{}, false
	}
	e, ok := s.entries[function][idx]
	return e, ok
}

// Functions lists the contracted functions of a file configuration.
func (s *Set) Functions() []string {
	if s == nil {
		return nil
	}
	var out []string
	for f := range s.entries {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func fromParam(pe summary.ParamEffect) Effect {
	return Effect{Read: pe.Read, Write: pe.Write, Retain: pe.Retain, ReturnAlias: pe.ReturnAlias, Evidence: pe.Evidence, Source: pe.Note}
}
