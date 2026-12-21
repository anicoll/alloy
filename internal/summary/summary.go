// Package summary is the structured function-effect system used by
// reclamation planning: for a function parameter it says whether the
// callee may read, write, retain or return an alias of the argument, and
// what evidence supports that claim.
//
// Evidence is kept distinct because it decides how a dependent
// transformation may be reported:
//
//   - language:        defined by the Go specification (builtins).
//   - inferred_static: derived by Alloy's own analysis of the callee body.
//   - package_summary: an audited summary of a library function.
//   - trusted_contract: a documented contract that cannot be checked
//     (io.Reader/io.Writer must not retain the slice). A result that rests
//     on it is conditional, never an unconditional static proof.
//   - unknown:         nothing is known; callers must assume retention.
package summary

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/types"
	"sort"
	"strings"
)

// Evidence says why an effect claim holds.
type Evidence string

// Evidence kinds.
const (
	EvidenceLanguage        Evidence = "language"
	EvidenceInferredStatic  Evidence = "inferred_static"
	EvidencePackageSummary  Evidence = "package_summary"
	EvidenceTrustedContract Evidence = "trusted_contract"
	EvidenceUnknown         Evidence = "unknown"
)

// ParamEffect is the effect of a call on one pointer-like argument.
type ParamEffect struct {
	Read        bool     `json:"read"`
	Write       bool     `json:"write"`
	Retain      bool     `json:"retain"`
	ReturnAlias bool     `json:"return_alias"`
	Evidence    Evidence `json:"evidence"`
	Note        string   `json:"note,omitempty"`
}

// NonRetaining reports whether the effect forbids retention and aliasing
// of the argument beyond the call.
func (e ParamEffect) NonRetaining() bool {
	return !e.Retain && !e.ReturnAlias && e.Evidence != EvidenceUnknown
}

// Unconditional reports whether the claim rests on proof or language
// semantics rather than a trusted external contract.
func (e ParamEffect) Unconditional() bool {
	return e.Evidence == EvidenceLanguage || e.Evidence == EvidenceInferredStatic || e.Evidence == EvidencePackageSummary
}

// Builtin returns the effect of a builtin on argument idx of n, and
// whether the builtin is modelled. Elements are assumed pointer-free: the
// caller decides whether the element type is eligible.
func Builtin(name string, idx, n int) (ParamEffect, bool) {
	lang := func(r, w bool, note string) ParamEffect {
		return ParamEffect{Read: r, Write: w, Evidence: EvidenceLanguage, Note: note}
	}
	switch name {
	case "len", "cap":
		return lang(false, false, "metadata only"), true
	case "copy":
		if idx == 0 {
			return lang(false, true, "destination of copy; writes min(len(dst), len(src)) elements"), true
		}
		return lang(true, false, "source of copy; elements are copied, not aliased"), true
	case "clear":
		return lang(false, true, "zeroes every element"), true
	case "append":
		// append(dst, src...) copies src's elements; the first argument may be
		// returned (aliased) or replaced and is not modelled.
		if idx >= 1 && idx == n-1 {
			return lang(true, false, "variadic source of append is copied element-wise"), true
		}
		return ParamEffect{}, false
	}
	return ParamEffect{}, false
}

// packageSummaries lists audited library functions that read their
// []byte arguments without retaining or returning them.
var packageSummaries = map[string]string{
	"bytes.Equal": "compares contents", "bytes.Compare": "compares contents",
	"bytes.Contains": "searches contents", "bytes.Count": "searches contents",
	"bytes.HasPrefix": "compares contents", "bytes.HasSuffix": "compares contents",
	"bytes.Index": "searches contents", "bytes.IndexByte": "searches contents",
	"bytes.LastIndex": "searches contents", "bytes.LastIndexByte": "searches contents",
	"bytes.EqualFold":         "compares contents",
	"hash/crc32.ChecksumIEEE": "hashes contents", "hash/crc32.Checksum": "hashes contents",
	"hash/crc32.Update": "hashes contents", "hash/adler32.Checksum": "hashes contents",
	"unicode/utf8.Valid": "scans contents", "unicode/utf8.RuneCount": "scans contents",
	"(encoding/binary.bigEndian).Uint16":    "reads bytes",
	"(encoding/binary.bigEndian).Uint32":    "reads bytes",
	"(encoding/binary.bigEndian).Uint64":    "reads bytes",
	"(encoding/binary.littleEndian).Uint16": "reads bytes",
	"(encoding/binary.littleEndian).Uint32": "reads bytes",
	"(encoding/binary.littleEndian).Uint64": "reads bytes",
}

// Package returns the audited summary for a library function identified by
// its SSA string (for example "bytes.Equal").
func Package(fullName string) (ParamEffect, bool) {
	note, ok := packageSummaries[fullName]
	if !ok {
		return ParamEffect{}, false
	}
	return ParamEffect{Read: true, Evidence: EvidencePackageSummary, Note: note}, true
}

// contractFuncs are library functions that only forward the byte slice at the
// given argument index to Read or Write, so they inherit the io contract.
var contractFuncs = map[string]int{
	"io.ReadFull":    1,
	"io.ReadAtLeast": 1,
	"io.CopyBuffer":  2,  // the scratch buffer is only handed to Read/Write
	"io.ReadAll":     -1, // allocates internally; never takes a caller buffer
	// bufio.ScanBytes is deliberately absent: it returns a reslice of its
	// argument as the token.
}

// Contract reports a function whose retention behaviour is exactly that of
// the Read/Write methods it forwards the argument to. Like IOContract the
// result is a trusted contract, not a proof.
func Contract(fullName string, argIdx int) (ParamEffect, bool) {
	idx, ok := contractFuncs[fullName]
	if !ok || idx != argIdx {
		return ParamEffect{}, false
	}
	return ParamEffect{
		Read: true, Write: true, Evidence: EvidenceTrustedContract,
		Note: fullName + " only passes the slice to io.Reader.Read / io.Writer.Write, which must not retain it (documented contract, not checked)",
	}, true
}

// ContractMethods names the io methods a Contract function hands its slice
// to: an implementation of one that keeps the slice breaks the contract.
func ContractMethods(fullName string) []string {
	if fullName == "io.CopyBuffer" {
		return []string{"Read", "Write"}
	}
	return []string{"Read"}
}

// decoderTargets are standard-library decoders that write through a pointer
// argument during the call and keep no reference to it afterwards: the
// destination index per function.
var decoderTargets = map[string]int{
	"encoding/json.Unmarshal":         1,
	"(*encoding/json.Decoder).Decode": 0,
	"encoding/xml.Unmarshal":          1,
	"(*encoding/xml.Decoder).Decode":  0,
	"(*encoding/gob.Decoder).Decode":  0,
	"encoding/json/v2.Unmarshal":      1,
	"encoding/json/v2.UnmarshalRead":  1,
}

// DecoderTarget reports whether argument argIdx of the function is the
// destination of a decoder. The result is a trusted contract, not a proof:
// the library does not document that it keeps no reference, and a
// destination whose type has its own unmarshaling methods runs code the
// analysis does not see (the caller must exclude such types).
func DecoderTarget(fullName string, argIdx int) (ParamEffect, bool) {
	idx, ok := decoderTargets[fullName]
	if !ok || idx != argIdx {
		return ParamEffect{}, false
	}
	return ParamEffect{
		Write: true, Evidence: EvidenceTrustedContract,
		Note: fullName + " writes through the destination during the call and keeps no reference to it afterwards (observed library behaviour, not a documented guarantee)",
	}, true
}

// IOContract reports whether sig has the shape of io.Reader.Read or
// io.Writer.Write, func(p []byte) (int, error), whose documentation
// forbids retaining p. The result is a trusted contract, not a proof.
func IOContract(name string, sig *types.Signature) (ParamEffect, bool) {
	if name != "Read" && name != "Write" {
		return ParamEffect{}, false
	}
	if sig == nil || sig.Params().Len() != 1 || sig.Results().Len() != 2 {
		return ParamEffect{}, false
	}
	if s, ok := sig.Params().At(0).Type().(*types.Slice); !ok || !isByte(s.Elem()) {
		return ParamEffect{}, false
	}
	if b, ok := sig.Results().At(0).Type().Underlying().(*types.Basic); !ok || b.Kind() != types.Int {
		return ParamEffect{}, false
	}
	if !types.Identical(sig.Results().At(1).Type(), types.Universe.Lookup("error").Type()) {
		return ParamEffect{}, false
	}
	return ParamEffect{
		Read: name == "Write", Write: name == "Read", Evidence: EvidenceTrustedContract,
		Note: "io." + map[string]string{"Read": "Reader", "Write": "Writer"}[name] + " implementations must not retain p (documented contract, not checked)",
	}, true
}

func isByte(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.Uint8
}

// TableDigest fingerprints the audited and contract tables, so a cache
// entry computed under one table is never reused under another.
func TableDigest() string {
	var lines []string
	for k, v := range packageSummaries {
		lines = append(lines, "pkg|"+k+"|"+v)
	}
	for k, v := range contractFuncs {
		lines = append(lines, fmt.Sprintf("contract|%s|%d", k, v))
	}
	for k, v := range decoderTargets {
		lines = append(lines, fmt.Sprintf("decoder|%s|%d", k, v))
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:8])
}
