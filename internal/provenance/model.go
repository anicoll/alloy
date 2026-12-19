// Package provenance relates allocations made inside reflection-based
// libraries and runtime helpers to the application objects that end up
// owning them (issue #77).
//
// Three kinds of evidence are kept apart and every association says which
// one it rests on:
//
//   - static: the destination type of a decode or reflection call, from the
//     program's types. It says which fields could receive storage, never
//     which allocation did.
//   - profile: an allocation profile's stacks, joined to a static decode site
//     by the application frame that called into the library. It says how
//     many bytes a mechanism allocated under that call.
//   - heap walk: pkg/ownership measuring the populated destination. It says
//     how much storage each field owns once the call has finished.
//
// A profile association never establishes ownership; only the combination of
// a static destination and a heap walk does, and where the evidence does not
// single out one field the bytes stay in an explicit ambiguous group.
// Nothing here changes a program.
package provenance

// SchemaVersion is the report JSON schema version.
const SchemaVersion = 1

// Field kinds in a destination tree.
const (
	KindStruct    = "struct"
	KindSlice     = "slice"
	KindArray     = "array"
	KindMap       = "map"
	KindString    = "string"
	KindPointer   = "pointer"
	KindInterface = "interface"
	KindScalar    = "scalar"
	KindCustom    = "custom_unmarshaler"
)

// Sinks: what storage a field can receive from a decoder.
const (
	SinkSliceBacking  = "slice_backing"
	SinkStringBytes   = "string_bytes"
	SinkMapStorage    = "map_storage"
	SinkPointerTarget = "pointer_target"
	SinkNone          = "none"
	// SinkDynamic: an interface value or custom unmarshaler: what it
	// allocates depends on code or data the type does not show.
	SinkDynamic = "dynamic"
)

// Field is one node of a destination type tree.
type Field struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Type string `json:"type"`
	Sink string `json:"sink"`
	// Omitted fields are never written by the decoder (unexported, or tagged
	// "-"), so they cannot receive storage.
	Omitted bool `json:"omitted,omitempty"`
	// Optional fields are pointers: storage exists only when the input
	// carries a value (a null or missing value leaves them nil).
	Optional bool `json:"optional,omitempty"`
	// Why explains a dynamic sink or a truncated recursion.
	Why string `json:"why,omitempty"`
}

// Site is one call that decodes into, or creates, a value of a known type.
type Site struct {
	ID       string `json:"id"`
	Position string `json:"position"`
	Function string `json:"function"`
	// Entry is the library function the application calls.
	Entry string `json:"entry"`
	// Kind is "decode" or "reflect_create".
	Kind string `json:"kind"`
	// Dest is the destination type, empty when unresolved.
	Dest     string  `json:"destination_type,omitempty"`
	Resolved bool    `json:"resolved"`
	Why      string  `json:"unresolved_reason,omitempty"`
	Fields   []Field `json:"fields,omitempty"`
}

// Summary counts a static report.
type Summary struct {
	Sites      int `json:"sites"`
	Resolved   int `json:"resolved"`
	Unresolved int `json:"unresolved"`
	Dynamic    int `json:"dynamic_fields"`
}

// Report is the static half: every decode and reflection-creation site with
// its destination tree.
type Report struct {
	SchemaVersion int     `json:"schema_version"`
	Tool          string  `json:"tool_version"`
	Sites         []Site  `json:"sites"`
	Summary       Summary `json:"summary"`
}
