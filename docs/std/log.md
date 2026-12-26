---
title: "Package log"
description: "Package log writes timestamped lines to standard error, in the form of Go's"
---

# Package log

Package log writes timestamped lines to standard error, in the form of Go's
log and default slog: "2009/11/10 23:00:00 INFO served path=/x ms=3".

log.Debug, Info, Warn and Error take a message and key, value pairs;
log.Print, Println, Printf, Fatal, Fatalf, Panic and Panicf are Go's log.
They are expanded at compile time, and arguments of a disabled level are not
evaluated.

## Constants

```
const LevelDebug Level = -4
```

what log.Debug writes at

```
const LevelInfo Level = 0
```

what log.Info writes at

```
const LevelWarn Level = 4
```

what log.Warn writes at

```
const LevelError Level = 8
```

what log.Error writes at

## Functions

```
func Debug(msg string, keyValues ...any)
```

Debug writes a line at LevelDebug: the message, then key=value pairs. Nothing is
evaluated if the level is disabled.

```
func Enabled(l Level) bool
```

Enabled reports whether messages at l are written.

```
func Error(msg string, keyValues ...any)
```

Error writes a line at LevelError: the message, then key=value pairs. Nothing is
evaluated if the level is disabled.

```
func Fatal(args ...any)
```

Fatal is Print followed by exit with status 1; defers don't run.

```
func Fatalf(format string, args ...any)
```

Fatalf is Printf followed by exit with status 1.

```
func Fatalln(args ...any)
```

Fatalln is Println followed by exit with status 1.

```
func Info(msg string, keyValues ...any)
```

Info writes a line at LevelInfo: the message, then key=value pairs. Nothing is
evaluated if the level is disabled.

```
func Panic(args ...any)
```

Panic is Print followed by a panic with the text.

```
func Panicf(format string, args ...any)
```

Panicf is Printf followed by a panic with the text.

```
func Panicln(args ...any)
```

Panicln is Println followed by a panic with the text.

```
func Print(args ...any)
```

Print writes its arguments as one line with the time.

```
func Printf(format string, args ...any)
```

Printf writes formatted text as one line with the time.

```
func Println(args ...any)
```

Println is Print with spaces between all arguments.

```
func SetLevel(l Level)
```

SetLevel drops the levelled messages below l. It starts at LevelInfo.

Uses: stdio

```
func Warn(msg string, keyValues ...any)
```

Warn writes a line at LevelWarn: the message, then key=value pairs. Nothing is
evaluated if the level is disabled.

## Types

### Level

```
type Level int
```

Level is how severe a message is, with the values of Go's slog.
