---
title: "Package encoding/csv"
description: "Package csv reads and writes comma separated values, RFC 4180, as Go does."
---

# Package encoding/csv

Package csv reads and writes comma separated values, RFC 4180, as Go does.


```go
r := csv.NewReader(text)
for {
	record := r.Read()?
	match record { Some(fields) => ... None => break }
}
```

## Functions

```
func NewReader(data string) Reader
```

NewReader reads a copy of data, with commas between fields.

```
func NewWriter(out os.File) Writer
```

NewWriter writes records to out, keeping its own handle on the file.

## Types

### Reader

```
type Reader struct {
	Comma rune
	Comment rune
	FieldsPerRecord int
	TrimLeadingSpace bool
	LazyQuotes bool
	// unexported fields
}
```

Reader reads records from a string. Set its fields before the first Read.

```
func (r mut Reader) Read() Result[Option[[]string]]
```

Read returns the next record, or None at the end.

```
func (r mut Reader) ReadAll() Result[[][]string]
```

ReadAll returns the records left, or the first error.

### Writer

```
type Writer struct {
	Comma rune
	UseCRLF bool
	// unexported fields
}
```

A Writer collects records; Flush writes them to its file, and String returns
them.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes the collected records to the file; Err if that fails.

```
func (w Writer) String() string
```

String is what has been written and not yet flushed.

```
func (w mut Writer) Write(record []string) Result[void]
```

Write adds a record to what Flush will write, quoting fields as needed.

```
func (w mut Writer) WriteAll(records [][]string) Result[void]
```

WriteAll writes every record and flushes.
