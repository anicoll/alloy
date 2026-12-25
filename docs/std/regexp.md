---
title: "Package regexp"
description: "Package regexp has Go's syntax (RE2) and leftmost-first matching, in time"
---

# Package regexp

Package regexp has Go's syntax (RE2) and leftmost-first matching, in time
linear in the input. Matching works on UTF-8 bytes. A Regexp is never
written after Compile, so any number of tasks may use one.

Not supported: \p and \P classes.

## Functions

```
func Compile(expr string) Result[Regexp]
```

Compile reads an expression.

```
func MatchString(pattern string, s string) Result[bool]
```

MatchString compiles an expression and matches once.

```
func MustCompile(expr string) Regexp
```

MustCompile is Compile for expressions written in the program.

```
func QuoteMeta(s string) string
```

QuoteMeta escapes every character that means something in an expression.

## Types

### Regexp

```
type Regexp struct { /* unexported fields */ }
```

Regexp is a compiled expression, made by Compile or MustCompile.

```
func (re Regexp) FindAllString(s string, n int) []string
```

FindAllString copies the text of the matches that don't overlap, at most n
of them if n >= 0. The list is empty when there is none.

```
func (re Regexp) FindAllStringIndex(s string, n int) [](int, int)
```

FindAllStringIndex lists the matches that don't overlap, at most n of them if
n >= 0.

```
func (re Regexp) FindAllStringSubmatch(s string, n int) [][]string
```

FindAllStringSubmatch is FindAllString with the groups: each entry is the
match followed by the text of every group.

```
func (re Regexp) FindString(s string) Option[string]
```

FindString is the leftmost match.

```
func (re Regexp) FindStringIndex(s string) Option[(int, int)]
```

FindStringIndex is where the leftmost match starts and ends.

```
func (re Regexp) FindStringSubmatch(s string) Option[[]string]
```

FindStringSubmatch is the text of the match and of each group.

```
func (re Regexp) FindStringSubmatchIndex(s string) Option[[]int]
```

FindStringSubmatchIndex gives the start and end of the leftmost match and of
each group; -1 for a group that took no part.

```
func (re Regexp) MatchString(s string) bool
```

MatchString reports whether s contains a match.

```
func (re Regexp) NumSubexp() int
```

NumSubexp is the number of parenthesised groups that capture.

```
func (re Regexp) ReplaceAllLiteralString(src string, repl string) string
```

ReplaceAllLiteralString replaces every match with repl as it stands.

```
func (re Regexp) ReplaceAllString(src string, repl string) string
```

ReplaceAllString replaces every match with repl, in which $1 or ${name} is
the text of a group.

```
func (re Regexp) ReplaceAllStringFunc(src string, f func(string) string) string
```

ReplaceAllStringFunc replaces every match with what f returns for it.

```
func (re Regexp) Split(s string, n int) []string
```

Split cuts s at the matches, into at most n pieces if n >= 0.

```
func (re Regexp) String() string
```

String is the expression the Regexp was compiled from.

```
func (re Regexp) SubexpIndex(name string) int
```

SubexpIndex is the number of the first group with this name, or -1.

```
func (re Regexp) SubexpNames() []string
```

SubexpNames lists the group names; the entry 0 and unnamed groups are "".
