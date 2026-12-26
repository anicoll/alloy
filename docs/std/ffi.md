---
title: "Package ffi"
description: "Package ffi passes text and memory between Alloy and C functions."
---

# Package ffi

Package ffi passes text and memory between Alloy and C functions.

A program declares a C function with extern func, and names the library it is
in with a "link" line in alloy.mod. An address is a Ptr. Give each kind of
thing that C hands out a type of its own, so that they can't be mixed up.
Don't export that type: anyone could make one of any number. Export a struct
that has it in a field that isn't exported, and closes it in its drop method:


```go
type db ffi.Ptr
```


```go
type DB struct {
	d db // 0 in a DB{} that anyone can write
}
```


```go
extern func sqlite3_open(name ffi.Ptr, d mut db) int32
extern func sqlite3_close(d db) int32
```


```go
name := ffi.NewCString("my.db")?
d := db(0)
if sqlite3_open(name.Ptr(), d) != 0 { .. }
```

Nothing checks an address, or what C does with one. A wrong one reads or
overwrites any memory of the program, so a dependency can import this package
only where the main module's alloy.mod has an "allow-c" line for it.

## Functions

```
func Bytes(p Ptr, n int) []byte
```

Bytes copies n bytes from p. It panics if n is negative, and if p is 0 and n
is not.

```
func NewCString(s string) Result[CString]
```

NewCString copies s. A text with a zero byte in it is an error, as C would
take it to end there.

```
func Text(p Ptr) string
```

Text copies the text at p up to its zero byte. It is "" for the address 0.
C text need not be UTF-8.

## Types

### CString

```
type CString struct { /* unexported fields */ }
```

CString is a text as C wants it, with a zero byte at its end. C may use it for
as long as the CString lives: keep it in a variable until C is done with it.

```
func (c CString) Ptr() Ptr
```

Ptr is where the text is, for a const char * parameter.

### Ptr

```
type Ptr int
```

Ptr is an address in C's memory, or 0 for none.
