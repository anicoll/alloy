package driver

// The stack trace of a panic. The linked program has DWARF line tables, which
// are large and slow to read at run time. They are boiled down here to one
// sorted table of addresses, appended to the executable where no loader looks,
// and read back by runtime/trace.c only when the program panics. Running code
// pays nothing for it.

import (
	"bytes"
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/anicoll/alloy/codegen"
)

const traceMagic = "ALYTRC01"

// inlined is a function body, or a copy of one inside another.
type inlined struct {
	name               string
	ranges             [][2]uint64
	callFile, callLine int // where it was called from; file -1 if unknown
	depth              int
	files              []*dwarf.LineFile
}

type lineRow struct {
	lo, hi uint64
	file   string
	line   int
}

type frame struct {
	name, file string
	line       int
	parent     int32 // the caller it was inlined into, -1 if none
}

// traceTable builds the table of an executable's Alloy functions.
func traceTable(f *elf.File) ([]byte, error) {
	d, err := f.DWARF()
	if err != nil {
		return nil, err
	}
	var funcs []*inlined
	var rows []lineRow
	names := map[dwarf.Offset]string{}
	var nameOf func(off dwarf.Offset) string
	nameOf = func(off dwarf.Offset) string {
		if n, ok := names[off]; ok {
			return n
		}
		names[off] = ""
		r := d.Reader()
		r.Seek(off)
		e, err := r.Next()
		if err != nil || e == nil {
			return ""
		}
		n, _ := e.Val(dwarf.AttrName).(string)
		if n == "" {
			for _, a := range []dwarf.Attr{dwarf.AttrAbstractOrigin, dwarf.AttrSpecification} {
				if o, ok := e.Val(a).(dwarf.Offset); ok {
					n = nameOf(o)
				}
			}
		}
		names[off] = n
		return n
	}
	r := d.Reader()
	for {
		cu, err := r.Next()
		if err != nil {
			return nil, err
		}
		if cu == nil {
			break
		}
		if p, _ := cu.Val(dwarf.AttrProducer).(string); cu.Tag != dwarf.TagCompileUnit || p != codegen.Producer {
			r.SkipChildren()
			continue
		}
		lr, err := d.LineReader(cu)
		if err != nil {
			return nil, err
		}
		if lr == nil {
			r.SkipChildren()
			continue
		}
		files := lr.Files()
		var prev dwarf.LineEntry
		have := false
		for {
			var e dwarf.LineEntry
			if err := lr.Next(&e); err == io.EOF {
				break
			} else if err != nil {
				return nil, err
			}
			if have && e.Address > prev.Address && prev.File != nil {
				rows = append(rows, lineRow{prev.Address, e.Address, prev.File.Name, prev.Line})
			}
			prev, have = e, !e.EndSequence
		}
		if !cu.Children {
			continue
		}
		var stack []bool // whether each open DIE is a function
		depth := 0
		for {
			e, err := r.Next()
			if err != nil {
				return nil, err
			}
			if e == nil {
				break
			}
			if e.Tag == 0 {
				if len(stack) == 0 {
					break
				}
				if stack[len(stack)-1] {
					depth--
				}
				stack = stack[:len(stack)-1]
				continue
			}
			isFunc := false
			if e.Tag == dwarf.TagSubprogram || e.Tag == dwarf.TagInlinedSubroutine {
				ranges, err := d.Ranges(e)
				if err == nil && len(ranges) > 0 {
					name, _ := e.Val(dwarf.AttrName).(string)
					if name == "" {
						name = nameOf(e.Offset)
					}
					fn := &inlined{name: name, ranges: ranges, depth: depth, files: files, callFile: -1}
					if e.Tag == dwarf.TagInlinedSubroutine {
						if v, ok := e.Val(dwarf.AttrCallFile).(int64); ok {
							fn.callFile = int(v)
						}
						if v, ok := e.Val(dwarf.AttrCallLine).(int64); ok {
							fn.callLine = int(v)
						}
					}
					funcs = append(funcs, fn)
					isFunc = true
				}
			}
			if e.Children {
				stack = append(stack, isFunc)
				if isFunc {
					depth++
				}
			}
		}
	}
	// Line tables alone describe only the functions that have something inlined
	// into them; the symbols name the rest.
	described := map[uint64]bool{}
	for _, fn := range funcs {
		if fn.depth == 0 {
			described[fn.ranges[0][0]] = true
		}
	}
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	for _, s := range syms {
		name, ok := strings.CutPrefix(s.Name, "al.")
		if ok && elf.ST_TYPE(s.Info) == elf.STT_FUNC && s.Size > 0 && !described[s.Value] {
			name, _, _ = strings.Cut(name, ".llvm.")
			funcs = append(funcs, &inlined{name: name, ranges: [][2]uint64{{s.Value, s.Value + s.Size}}})
		}
	}
	if len(funcs) == 0 {
		return nil, errors.New("no functions in the debug information")
	}
	return encodeTrace(funcs, rows), nil
}

func encodeTrace(funcs []*inlined, rows []lineRow) []byte {
	sort.Slice(rows, func(i, j int) bool { return rows[i].lo < rows[j].lo })
	// Every place where what there is to say can change.
	var cuts []uint64
	type ev struct {
		at    uint64
		start bool
		fn    *inlined
	}
	var evs []ev
	for _, f := range funcs {
		for _, r := range f.ranges {
			if r[1] > r[0] {
				evs = append(evs, ev{r[0], true, f}, ev{r[1], false, f})
				cuts = append(cuts, r[0], r[1])
			}
		}
	}
	for _, r := range rows {
		cuts = append(cuts, r.lo, r.hi)
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i] < cuts[j] })
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].at < evs[j].at })

	var strs bytes.Buffer
	strAt := map[string]uint32{}
	str := func(s string) uint32 {
		if n, ok := strAt[s]; ok {
			return n
		}
		n := uint32(strs.Len())
		strs.WriteString(s)
		strs.WriteByte(0)
		strAt[s] = n
		return n
	}
	var frames []frame
	frameAt := map[frame]int32{}
	intern := func(f frame) int32 {
		if n, ok := frameAt[f]; ok {
			return n
		}
		n := int32(len(frames))
		frames = append(frames, f)
		frameAt[f] = n
		return n
	}
	type entry struct {
		addr  uint64
		frame int32
	}
	var entries []entry
	active := map[*inlined]int{}
	next, row := 0, 0
	for i, at := range cuts {
		if i > 0 && at == cuts[i-1] {
			continue
		}
		for next < len(evs) && evs[next].at <= at {
			if evs[next].start {
				active[evs[next].fn]++
			} else if active[evs[next].fn]--; active[evs[next].fn] == 0 {
				delete(active, evs[next].fn)
			}
			next++
		}
		for row < len(rows) && rows[row].hi <= at {
			row++
		}
		var chain []*inlined
		for f := range active {
			chain = append(chain, f)
		}
		sort.Slice(chain, func(i, j int) bool { return chain[i].depth < chain[j].depth })
		n := int32(-1)
		for k, fn := range chain {
			file, line := "", 0
			if k+1 < len(chain) {
				in := chain[k+1]
				if in.callFile >= 0 && in.callFile < len(in.files) && in.files[in.callFile] != nil {
					file, line = in.files[in.callFile].Name, in.callLine
				}
			} else if row < len(rows) && rows[row].lo <= at {
				file, line = rows[row].file, rows[row].line
			}
			// Wrappers the compiler made are not the program's functions.
			if !strings.HasPrefix(fn.name, "alloy_") && !strings.HasPrefix(fn.name, "c.") && !strings.HasPrefix(fn.name, "shim.") && !strings.HasPrefix(fn.name, "drop.") && !strings.HasSuffix(fn.name, "$task") {
				n = intern(frame{fn.name, shortFile(file), line, n})
			}
		}
		if len(entries) == 0 || entries[len(entries)-1].frame != n {
			entries = append(entries, entry{at, n})
		}
	}

	// Header, entries, frames, strings.
	var b bytes.Buffer
	u32 := func(v uint32) { binary.Write(&b, binary.LittleEndian, v) }
	var frameBytes bytes.Buffer
	for _, f := range frames {
		binary.Write(&frameBytes, binary.LittleEndian, [4]uint32{str(f.name), str(f.file), uint32(f.line), uint32(f.parent)})
	}
	u32(uint32(len(entries)))
	u32(uint32(len(frames)))
	for _, e := range entries {
		binary.Write(&b, binary.LittleEndian, e.addr)
		binary.Write(&b, binary.LittleEndian, int64(e.frame))
	}
	b.Write(frameBytes.Bytes())
	b.Write(strs.Bytes())
	return b.Bytes()
}

// shortFile writes a path relative to where the program was built from.
func shortFile(p string) string {
	if wd, err := os.Getwd(); err == nil {
		if rest, ok := strings.CutPrefix(p, wd+"/"); ok {
			return rest
		}
	}
	return p
}

// addTrace appends the table to the executable at path and, unless the debug
// information is wanted, takes that and the symbols away.
func addTrace(path string, strip bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil // not ELF: no trace on this system
	}
	table, err := traceTable(f)
	if err != nil {
		table = nil // a program with no trace is better than no program
	}
	if strip && f.Class == elf.ELFCLASS64 && f.ByteOrder == binary.LittleEndian {
		// A program needs only what the segments cover: what follows is symbols,
		// debug information and the section headers.
		var end uint64
		for _, p := range f.Progs {
			end = max(end, p.Off+p.Filesz)
		}
		if end > 64 && end <= uint64(len(data)) {
			data = data[:end]
			le := binary.LittleEndian
			le.PutUint64(data[0x28:], 0) // e_shoff
			le.PutUint16(data[0x3c:], 0) // e_shnum
			le.PutUint16(data[0x3e:], 0) // e_shstrndx
		}
	}
	if table != nil {
		data = append(data, table...)
		data = binary.LittleEndian.AppendUint64(data, uint64(len(table)))
		data = append(data, traceMagic...)
	}
	defer noForks()()
	return os.WriteFile(path, data, 0o755)
}
