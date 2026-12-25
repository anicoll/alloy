---
title: "Package text/tabwriter"
description: "Package tabwriter lines up tab separated columns, by Go's rules: a cell ends"
---

# Package text/tabwriter

Package tabwriter lines up tab separated columns, by Go's rules: a cell ends
at a tab, and a column is as wide as the widest cell in a run of lines that
have it. The text after a line's last tab isn't part of a column.


```go
w := tabwriter.NewWriter(os.Stdout, 0, 8, 1, ' ', 0)
fmt.Fprintf(w, "name\tsize\t\n")
w.Flush()
```

## Constants

```
const AlignRight uint = 4
```

flag: pad cells on the left

```
const Debug uint = 32
```

flag: print '|' between columns

## Functions

```
func NewWriter(out os.File, minwidth int, tabwidth int, padding int, padchar byte, flags uint) Writer
```

NewWriter writes to out, as Go's tabwriter.NewWriter does. A negative size
panics.

## Types

### Writer

```
type Writer struct { /* unexported fields */ }
```

Writer collects text; Format or Flush lines its columns up.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes the lined up text to the file.

```
func (w mut Writer) Format() string
```

Format returns what was written with the columns lined up, and empties the
writer.

```
func (w mut Writer) Write(p []byte) Result[int]
```

Write collects p. It never returns Err.

```
func (w mut Writer) WriteString(s string) Result[int]
```

WriteString collects s. It never returns Err.
