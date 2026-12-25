---
title: "Package fmt"
description: "Package fmt formats text. The calls are expanded by the compiler, which checks"
---

# Package fmt

Package fmt formats text. The calls are expanded by the compiler, which checks
the verbs against the arguments, so no values are boxed at run time.
Verbs: %v %d %s %q %f %e %g %x %X %o %b %c %t %T, with width, precision and flags.

## Functions

```
func Eprint(args ...any)
```

Eprint writes its arguments to standard error.

```
func Eprintf(format string, args ...any)
```

Eprintf writes formatted text to standard error.

```
func Eprintln(args ...any)
```

Eprintln writes its arguments with spaces between them and a newline to
standard error.

```
func Errorf(format string, args ...any) error
```

Errorf makes an error with the formatted message.

```
func Fprint(w, args ...any)
```

Fprint writes its arguments to a writer.

```
func Fprintf(w, format string, args ...any)
```

Fprintf writes formatted text to a writer.

```
func Fprintln(w, args ...any)
```

Fprintln writes its arguments with spaces between them and a newline.

```
func Print(args ...any)
```

Print writes its arguments to standard output.

```
func Printf(format string, args ...any)
```

Printf writes formatted text to standard output.

```
func Println(args ...any)
```

Println writes its arguments with spaces between them and a newline.

```
func Sprint(args ...any) string
```

Sprint returns what Print would write.

```
func Sprintf(format string, args ...any) string
```

Sprintf returns the formatted text.

```
func Sprintln(args ...any) string
```

Sprintln returns what Println would write.
