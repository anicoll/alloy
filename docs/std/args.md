---
title: "Package args"
description: "Package args parses a command line: named flags with defaults, positional"
---

# Package args

Package args parses a command line: named flags with defaults, positional
arguments and a generated --help.


```go
p := args.New("greet", "Say hello")
p.Int("n", 1, "how many times")
p.Bool("loud", false, "shout")
p.Usage("name...")
cl := p.MustParse()
n := cl.IntValue("n")
```

Flags are written -n 3, -n=3, --n 3 or --n=3. A bool flag takes no value
(-loud), or one after "=" (-loud=false). Flags and positional arguments may
be mixed. "--" ends the flags.

## Functions

```
func New(name string, about string) Parser
```

New returns a parser for the program called name; about is one line saying
what it does.

## Types

### CommandLine

```
type CommandLine struct { /* unexported fields */ }
```

CommandLine is the result of parsing.

```
func (c CommandLine) Args() &[]string
```

Args are the positional arguments.

```
func (c CommandLine) BoolValue(name string) bool
```

BoolValue is the value of the bool flag called name. It panics if no flag
has that name.

```
func (c CommandLine) IntValue(name string) int
```

IntValue is the value of the int flag called name. It panics if no flag has
that name.

```
func (c CommandLine) StringValue(name string) &string
```

StringValue is the value of the string flag called name. It panics if no
flag has that name.

```
func (c CommandLine) StringsValue(name string) &[]string
```

StringsValue is every value the flag called name was given, in order. It
panics if no flag has that name.

### Parser

```
type Parser struct { /* unexported fields */ }
```

Parser describes the command line a program accepts: declare the flags, then
call Parse or MustParse.

```
func (p mut Parser) Bool(name string, def bool, help string)
```

Bool declares a flag that is on or off.

```
func (p Parser) Help() string
```

Help is the text printed for -h and --help.

```
func (p mut Parser) Int(name string, def int, help string)
```

Int declares a flag that takes a whole number.

```
func (p Parser) MustParse() CommandLine
```

MustParse parses os.Args(). On a mistake it prints the error to standard
error and exits with status 2.

Uses: stdio, process

```
func (p Parser) Parse(argv []string) Result[CommandLine]
```

Parse reads the arguments that follow the program name. -h and --help print
the help and exit with status 0, unless the program declares those flags.

Uses: stdio, process

```
func (p mut Parser) String(name string, def string, help string)
```

String declares a flag that takes text.

```
func (p mut Parser) Strings(name string, help string)
```

Strings declares a flag that takes text and may be given several times.

```
func (p mut Parser) Usage(positional string)
```

Usage describes the positional arguments in the help text.
