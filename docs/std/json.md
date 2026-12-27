---
title: "Package json"
description: "Package json reads and writes JSON. Encode and Decode are compiled for each"
---

# Package json

Package json reads and writes JSON. Encode and Decode are compiled for each
type they are used with: no reflection. Struct fields map to their names, or
to `json:"name,omitempty"` tags; only exported fields take part.

Enums have no JSON form of their own. A variant without payload is its name,
"Empty"; one with a payload is an object, {"Circle":2}; several payloads are
a list, {"Rect":[1,2]}.

## Functions

```
func Decode[T any](text string) Result[T]
```

Decode reads one JSON value into a T. Unknown object keys are ignored and
missing ones leave the zero value.

```
func Encode[T any](v T) string
```

Encode is the compact JSON of v. It panics on a NaN or infinite float.

```
func EncodeIndent[T any](v T, prefix string, indent string) string
```

EncodeIndent is Encode with every element on its own line, as Go's
MarshalIndent.

```
func Indent(text string, prefix string, indent string) string
```

Indent rewrites compact or spaced JSON with one element per line.

```
func Parse(text string) Result[Value]
```

Parse reads any JSON value.

```
func Valid(text string) bool
```

Valid reports whether text is one JSON value.

## Types

### Error

```
type Error struct {
	Line int
	Column int
	Problem string
	// unexported fields
}
```

Error is why a text couldn't be decoded, and where in it.

```
func (e Error) Error() string
```

Error is the text of the error.

```
func (e Error) Kind() errors.Kind
```

Kind is EOF if the text ended too early, for errors.Is.

### Value

```
type Value enum {
	Null
	Bool(bool)
	Int(int)
	Float(float64)
	Str(string)
	Array([]Value)
	Object(map[string]Value)
}
```

Value is any JSON value: match on it, or use Get, At and the As methods.

```
func (v Value) AsBool() Option[bool]
```

AsBool is a boolean, or None.

```
func (v Value) AsFloat() Option[float64]
```

AsFloat accepts either kind of number.

```
func (v Value) AsInt() Option[int]
```

AsInt is a number held as an int, or None. A number written with a fraction
or exponent is a Float.

```
func (v Value) AsString() Option[&string]
```

AsString borrows the text of a string, or is None.

```
func (v Value) At(i int) Option[&Value]
```

At is the element of an array.

```
func (v Value) Get(key string) Option[&Value]
```

Get is the member of an object, or None if v isn't an object or has none.

```
func (v Value) IsNull() bool
```

IsNull reports whether v is null.

```
func (v Value) Len() int
```

Len is the number of elements of an array or members of an object, else 0.

```
func (v Value) String() string
```

String is the compact JSON of the value.
