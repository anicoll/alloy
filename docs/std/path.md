---
title: "Package path"
description: "Package path handles slash separated file paths. Functions that only cut a"
---

# Package path

Package path handles slash separated file paths. Functions that only cut a
path return a borrowed window and allocate nothing.

## Functions

```
func Abs(p string) Result[string]
```

Abs is the path from the root, cleaned.

Uses: process

```
func Base(p string) &string
```

Base is the last element: "c" for "a/b/c". It is "." for an empty path.

```
func Clean(p string) string
```

Clean removes repeated slashes, "." and resolvable "..".

```
func Dir(p string) string
```

Dir is all but the last element, cleaned: "a/b" for "a/b/c", "." for "c".

```
func Ext(p string) &string
```

Ext is the suffix from the last dot of the last element, or "".

```
func Glob(pattern string) Result[[]string]
```

Glob lists the files that match a pattern, in order. Only a bad pattern is an
error.

Uses: files

```
func IsAbs(p string) bool
```

IsAbs reports whether p starts at the root.

```
func Join(a string, b string) string
```

Join puts a slash between two paths and cleans the result. An empty part is
left out.

```
func Match(pattern string, name string) Result[bool]
```

Match reports whether name matches a shell pattern as a whole: *, ?, [a-z],
[^abc] and \ escapes; neither * nor ? crosses a slash.

```
func Rel(base string, target string) Result[string]
```

Rel is the path that leads from base to target: Join(base, Rel) names the
same file as target.

```
func Split(p string) (&string, &string)
```

Split cuts after the last slash: Split("a/b/c") is "a/b/" and "c".
