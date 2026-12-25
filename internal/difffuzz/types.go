package main

import (
	"fmt"
	"strings"
)

type Kind int

const (
	Int Kind = iota
	Float
	Bool
	String
	List
	Array
	Struct
	Map
	Enum
	Option
	Result
)

// Type is a type of the generated program.
type Type struct {
	K        Kind
	Name     string // spelling, the same in both languages unless GName is set
	GName    string
	Bits     int
	Signed   bool
	Elem     *Type
	Key      *Type
	Len      int
	Fields   []*Type
	Variants [][]*Type
}

func (t *Type) a() string { return t.Name }

func (t *Type) g() string {
	if t.GName != "" {
		return t.GName
	}
	return t.Name
}

// id is the type's name inside an identifier.
func (t *Type) id() string {
	return strings.NewReplacer("[", "L", "]", "_", " ", "").Replace(t.Name)
}

func (t *Type) node() *Node { return n(t.a(), t.g()) }

// copyType reports whether Alloy copies the value on assignment.
func (t *Type) copyType() bool {
	switch t.K {
	case Int, Float, Bool:
		return true
	case Array:
		return t.Elem.copyType()
	case Struct:
		for _, f := range t.Fields {
			if !f.copyType() {
				return false
			}
		}
		return true
	case Enum:
		for _, v := range t.Variants {
			for _, f := range v {
				if !f.copyType() {
					return false
				}
			}
		}
		return true
	case Option:
		return t.Elem.copyType()
	}
	return false
}

// shallow reports whether Go's assignment already copies the whole value.
func (t *Type) shallow() bool {
	switch t.K {
	case Int, Float, Bool, String:
		return true
	case Array:
		return t.Elem.shallow()
	case Struct:
		for _, f := range t.Fields {
			if !f.shallow() {
				return false
			}
		}
		return true
	case Enum:
		for _, v := range t.Variants {
			for _, f := range v {
				if !f.shallow() {
					return false
				}
			}
		}
		return true
	case Option, Result:
		return t.Elem.shallow()
	}
	return false
}

func (t *Type) comparable() bool {
	switch t.K {
	case Int, Float, Bool, String:
		return true
	case Array:
		return t.Elem.comparable()
	case Struct:
		for _, f := range t.Fields {
			if !f.comparable() {
				return false
			}
		}
		return true
	}
	return false
}

var intTypes = []*Type{
	{K: Int, Name: "int", Bits: 64, Signed: true},
	{K: Int, Name: "int8", Bits: 8, Signed: true},
	{K: Int, Name: "int16", Bits: 16, Signed: true},
	{K: Int, Name: "int32", Bits: 32, Signed: true},
	{K: Int, Name: "int64", Bits: 64, Signed: true},
	{K: Int, Name: "uint", Bits: 64},
	{K: Int, Name: "uint8", Bits: 8},
	{K: Int, Name: "uint16", Bits: 16},
	{K: Int, Name: "uint32", Bits: 32},
	{K: Int, Name: "uint64", Bits: 64},
}

var (
	tInt    = intTypes[0]
	tF32    = &Type{K: Float, Name: "float32", Bits: 32}
	tF64    = &Type{K: Float, Name: "float64", Bits: 64}
	tBool   = &Type{K: Bool, Name: "bool"}
	tString = &Type{K: String, Name: "string"}
)

func listOf(e *Type) *Type { return &Type{K: List, Name: "[]" + e.a(), GName: "[]" + e.g(), Elem: e} }
func arrayOf(n int, e *Type) *Type {
	return &Type{K: Array, Name: fmt.Sprintf("[%d]%s", n, e.a()), GName: fmt.Sprintf("[%d]%s", n, e.g()), Elem: e, Len: n}
}
func mapOf(k, v *Type) *Type {
	m := "map[" + k.a() + "]" + v.a()
	return &Type{K: Map, Name: m, GName: "map[" + k.g() + "]" + v.g(), Key: k, Elem: v}
}
func optionOf(e *Type) *Type {
	return &Type{K: Option, Name: "Option[" + e.a() + "]", GName: "Opt[" + e.g() + "]", Elem: e}
}
func resultOf(e *Type) *Type {
	return &Type{K: Result, Name: "Result[" + e.a() + "]", GName: "Res[" + e.g() + "]", Elem: e}
}
