package provenance

import (
	"regexp"
	"strconv"
	"strings"
)

// Evidence labels. They are kept on every row so a reader can tell a
// language-defined fact from a toolchain observation.
const (
	EvidenceProfile  = "profile"
	EvidenceHeapWalk = "profile+heap_walk"
)

// Mechanisms: what the allocating helper does, independent of who ends up
// owning the storage.
const (
	MechSliceGrowth = "slice_growth"
	MechString      = "string_bytes"
	MechMapStorage  = "map_storage"
	MechTypedObject = "typed_object"
	MechBuffer      = "dependency_buffer"
	MechInterface   = "interface_boxing"
	MechRuntime     = "runtime_internal"
	MechUnknown     = "unknown"
)

// Ownership classes (issue #77 section 2).
const (
	OwnDependencyTemporary = "dependency_temporary"
	OwnDependencyRetained  = "dependency_retained"
	OwnCallerReturn        = "caller_owned_return"
	OwnCallerField         = "caller_owned_field"
	OwnShared              = "shared"
	OwnRuntimeInternal     = "runtime_internal"
	OwnUnknown             = "unknown"
	// OwnCallerCandidate is what a profile alone can say about a helper that
	// builds the destination: the bytes may end up in the caller's object,
	// or may have been superseded; only a heap walk decides.
	OwnCallerCandidate = "caller_owned_candidate"
)

// Helper is one recognised allocation helper.
type Helper struct {
	// Func matches the allocating frame's function name exactly.
	Func      string
	Mechanism string
	Sink      string
	Ownership string
	// From and To bound the Go minor versions the name and role were
	// verified against (inclusive; To 0 means no upper bound verified).
	From, To int
	Note     string
}

// Helpers is the version-aware table. A frame that matches no entry, or a
// toolchain outside every entry's verified range, is unknown attribution:
// the runtime's helper names are implementation details and are not
// assumed stable.
var Helpers = []Helper{
	{"reflect.growslice", MechSliceGrowth, SinkSliceBacking, OwnCallerCandidate, 18, 27, "reflect.Value.grow: backing arrays of decoded slices, one per growth step"},
	{"reflect.unsafe_NewArray", MechSliceGrowth, SinkSliceBacking, OwnCallerCandidate, 18, 27, "reflect.MakeSlice"},
	{"reflect.MakeSlice", MechSliceGrowth, SinkSliceBacking, OwnCallerCandidate, 18, 27, "reflect.MakeSlice allocates the backing array itself"},
	{"reflect.unsafe_New", MechTypedObject, SinkPointerTarget, OwnCallerCandidate, 18, 27, "reflect.New"},
	{"reflect.makemap", MechMapStorage, SinkMapStorage, OwnCallerCandidate, 18, 27, "reflect.MakeMap(WithSize)"},
	{"reflect.mapassign_faststr0", MechMapStorage, SinkMapStorage, OwnCallerCandidate, 20, 27, "reflect.Value.SetMapIndex with a string key; name seen from Go 1.20"},
	{"reflect.mapassign_faststr", MechMapStorage, SinkMapStorage, OwnCallerCandidate, 18, 19, "reflect.Value.SetMapIndex with a string key (pre-1.20 name)"},
	{"reflect.mapassign", MechMapStorage, SinkMapStorage, OwnCallerCandidate, 18, 27, "reflect.Value.SetMapIndex, general key"},
	{"encoding/json/v2.makeString", MechString, SinkStringBytes, OwnCallerCandidate, 26, 27, "decoded string bytes (json/v2, Go 1.26)"},
	{"encoding/json.(*decodeState).literalStore", MechString, SinkStringBytes, OwnCallerCandidate, 18, 27, "decoded string bytes (json v1)"},
	{"runtime.convT", MechInterface, SinkNone, OwnUnknown, 18, 27, "interface boxing: a runtime helper; the box's owner is not in the stack"},
	{"runtime.convTstring", MechInterface, SinkNone, OwnUnknown, 18, 27, "interface boxing of a string"},
	{"bytes.growSlice", MechBuffer, SinkNone, OwnDependencyTemporary, 18, 27, "bytes.Buffer growth: a decoder scratch buffer unless the buffer is returned"},
	{"encoding/json/jsontext.(*Decoder).fetch", MechBuffer, SinkNone, OwnDependencyTemporary, 26, 27, "json/v2 input buffer"},
}

var versionRE = regexp.MustCompile(`^go1\.(\d+)`)

// Minor extracts N from "go1.N[.P]"; ok is false for anything else
// (devel, gccgo, empty): such a toolchain gets unknown attribution.
func Minor(v string) (int, bool) {
	m := versionRE.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// Lookup finds the helper for an allocating frame under a toolchain
// version. The second result is false when no verified entry applies.
func Lookup(function, goVersion string) (Helper, bool) {
	minor, ok := Minor(goVersion)
	if !ok {
		return Helper{}, false
	}
	for _, h := range Helpers {
		if h.Func != function {
			continue
		}
		if minor >= h.From && (h.To == 0 || minor <= h.To) {
			return h, true
		}
	}
	return Helper{}, false
}

// KnownName reports whether the function is in the table for some version:
// the difference between "unknown helper" and "known helper, unverified
// toolchain" is reported to the user.
func KnownName(function string) bool {
	for _, h := range Helpers {
		if h.Func == function {
			return true
		}
	}
	return false
}

// Supported reports whether any table entry was verified for the version.
func Supported(goVersion string) bool {
	minor, ok := Minor(goVersion)
	if !ok {
		return false
	}
	for _, h := range Helpers {
		if minor >= h.From && (h.To == 0 || minor <= h.To) {
			return true
		}
	}
	return false
}
