---
title: "Package os/exec"
description: "Package exec runs other programs."
---

# Package os/exec

Package exec runs other programs.


```go
out := exec.Run("git", "status")?        // captured output and exit code
```


```go
cmd := exec.Command("sort", "-r")
cmd.Stdin = "a\nb\n"
out := cmd.Run()?
```


```go
p := exec.Command("tail", "-f", path).Start()?   // streaming
sc := bufio.NewScanner(p.Stdout)
```

## Functions

```
func Command(name string, args ...string) Cmd
```

Command is a Cmd for a program and its arguments. Nothing runs yet.

```
func LookPath(name string) Result[string]
```

LookPath finds a program as Run would.

Uses: files, env

```
func Run(name string, args ...string) Result[Output]
```

Run is Command(name, args...).Run().

Uses: exec

## Types

### Cancelled

```
type Cancelled struct {
	Path string
}
```

Cancelled is the error of a program whose task was cancelled.

```
func (c Cancelled) Error() string
```

Error is the text of the error.

```
func (c Cancelled) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Cmd

```
type Cmd struct {
	Path string
	Args []string
	Dir string
	Env []string
	Stdin string
	MergeStderr bool
}
```

Cmd describes a program to run. Make one with Command and set the fields.

```
func (c Cmd) Attach() Result[int]
```

Attach runs the program on this program's own standard streams, as for an
editor or a build step, and returns its exit status.

Uses: exec

```
func (c Cmd) Run() Result[Output]
```

Run runs the program to completion and collects what it wrote. A non-zero
exit status is not an error: see Output.Code and Check. In a cancelled scope
the program is killed.

Uses: exec

```
func (c Cmd) Start() Result[Process]
```

Start runs the program in the background. Read Stdout to the end before Wait,
or a program with much to say never finishes.

Uses: exec

```
func (c Cmd) StartAll() Result[Process]
```

StartAll is Start with standard error on a pipe too.

Uses: exec

### Error

```
type Error struct {
	Path string
	Code int
	// unexported fields
}
```

Error is a program that couldn't be started or waited for: its name and the
system's error number.

```
func (e Error) Error() string
```

Error is the text of the error.

```
func (e Error) Kind() errors.Kind
```

Kind says what sort of failure it is, for errors.Is.

### Output

```
type Output struct {
	Stdout string
	Stderr string
	Code int
	Signal int
}
```

Output is what a program that Run ran wrote, and how it ended.

```
func (o own Output) Check() Result[Output]
```

Check turns a failed exit status into an error carrying standard error.

```
func (o Output) Success() bool
```

Success reports whether the exit status was 0.

### Process

```
type Process struct {
	Pid int
	Stdin os.File
	Stdout os.File
	Stderr os.File
	// unexported fields
}
```

A Process is a started program. Stdin and Stdout are pipes to it; its
standard error is this program's unless PipeStderr asked for it.

```
func (p Process) Kill() Result[void]
```

Kill sends SIGKILL. After Wait it does nothing.

Uses: exec

```
func (p Process) Signal(sig int) Result[void]
```

Signal sends a signal to the program; Err if that fails. After Wait it does
nothing.

Uses: exec

```
func (p mut Process) Wait() Result[int]
```

Wait closes Stdin, waits for the program and returns its exit status.

Uses: exec
