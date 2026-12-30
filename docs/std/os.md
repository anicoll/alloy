---
title: "Package os"
description: "Package os: arguments, environment, files and directories."
---

# Package os

Package os: arguments, environment, files and directories.

## Constants

```
const O_RDONLY = 0
```

How OpenFile opens: one of O_RDONLY, O_WRONLY and O_RDWR, with any others
added by |.

```
const O_WRONLY = 1
```

O_WRONLY opens for writing only.

```
const O_RDWR = 2
```

O_RDWR opens for reading and writing.

```
const O_CREATE = 64
```

O_CREATE makes the file if there is none.

```
const O_EXCL = 128
```

O_EXCL with O_CREATE fails if the file is there already.

```
const O_TRUNC = 512
```

O_TRUNC empties the file.

```
const O_APPEND = 1024
```

O_APPEND makes every write go to the end.

```
const SeekStart = 0
```

Where Seek counts from: the start of the file.

```
const SeekCurrent = 1
```

SeekCurrent counts from the current position.

```
const SeekEnd = 2
```

SeekEnd counts from the end of the file.

```
const ModeDir FileMode = 2147483648
```

a directory

```
const ModeSymlink FileMode = 134217728
```

a symbolic link

```
const ModeDevice FileMode = 67108864
```

a device

```
const ModeNamedPipe FileMode = 33554432
```

a named pipe

```
const ModeSocket FileMode = 16777216
```

a socket

```
const ModeSetuid FileMode = 8388608
```

set user id

```
const ModeSetgid FileMode = 4194304
```

set group id

```
const ModeSticky FileMode = 1048576
```

sticky

```
const ModePerm FileMode = 511
```

the permission bits, 0o777

```
const Interrupt Signal = 2
```

the same as SIGINT

```
const Kill Signal = 9
```

cannot be caught

```
const SIGHUP Signal = 1
```

hangup

```
const SIGINT Signal = 2
```

interrupt, as from Ctrl-C

```
const SIGQUIT Signal = 3
```

quit

```
const SIGUSR1 Signal = 10
```

for the program to use

```
const SIGUSR2 Signal = 12
```

for the program to use

```
const SIGPIPE Signal = 13
```

write to a closed pipe

```
const SIGTERM Signal = 15
```

request to stop

## Functions

```
func AppendFile(path string, data string) Result[void]
```

AppendFile adds data to the end of the file at path, creating it if needed.

Uses: files

```
func Args() []string
```

Args is the command line, the program's own name first.

Uses: process

```
func Chdir(path string) Result[void]
```

Chdir changes the working directory of the whole process.

Uses: process

```
func Chmod(path string, mode FileMode) Result[void]
```

Chmod sets the permission, setuid, setgid and sticky bits of a file.

Uses: files

```
func CopyFile(src string, dst string) Result[void]
```

CopyFile copies src over dst, keeping the permissions of a new dst.

Uses: files

```
func Create(path string) Result[File]
```

Create opens for writing, emptying the file.

Uses: files

```
func CreateTemp(dir string, pattern string) Result[(File, string)]
```

CreateTemp makes and opens a new file in dir ("" is TempDir) and returns it
with its path. The random part replaces the last "*" of pattern.

Uses: files, env

```
func Exists(path string) bool
```

Exists reports whether Stat succeeds: false also when the file cannot be
looked at.

Uses: files

```
func Exit(code int)
```

Exit ends the program with the status code. Deferred calls are not run.

Uses: process

```
func Getenv(name string) Option[string]
```

Getenv is the value of an environment variable, or None if it is not set.

Uses: env

```
func Getpid() int
```

Getpid is the id of this process.

Uses: process

```
func Getwd() Result[string]
```

Getwd is the working directory.

Uses: process

```
func Hostname() Result[string]
```

Hostname is the name of the machine.

Uses: env

```
func Lstat(path string) Result[FileInfo]
```

Lstat describes a symbolic link itself.

Uses: files

```
func Mkdir(path string) Result[void]
```

Mkdir makes one directory.

Uses: files

```
func MkdirAll(path string) Result[void]
```

MkdirAll makes a directory and any parents it needs. One that is there
already is fine.

Uses: files

```
func MkdirTemp(dir string, pattern string) Result[string]
```

MkdirTemp makes a new directory and returns its path.

Uses: files, env

```
func Mmap(path string) Result[Mapped]
```

Mmap maps the file at path read-only, without copying it. The file is
closed again at once; the mapping stays.

The contents aren't a snapshot: a write to the file, by this program or
another, can change the bytes while they are borrowed. Copy what must stay
as it is, with string(m.Bytes()) or m.Bytes().clone().

Warning: do not truncate the file while it is mapped. Touching a page
beyond the new end of file can kill the program with SIGBUS, bytes in
the last page past the new end may read as zero, and Len keeps
reporting the length the file had when it was mapped.

Uses: files

```
func NewFile(fd int) File
```

NewFile wraps an open descriptor, which is closed with the File.

Uses: files

```
func Open(path string) Result[File]
```

Open opens for reading.

Uses: files

```
func OpenAppend(path string) Result[File]
```

OpenAppend opens for writing at the end, creating the file if needed.

Uses: files

```
func OpenFile(path string, flags int, perm FileMode) Result[File]
```

OpenFile is the general form of Open and Create: flags are O_RDONLY and
friends, perm the permissions of a file it makes.

Uses: files

```
func ReadDir(path string) Result[[]string]
```

ReadDir lists the names in a directory, sorted.

Uses: files

```
func ReadDirEntries(path string) Result[[]DirEntry]
```

ReadDirEntries lists a directory, sorted by name. Unlike a Stat of each
name, telling directories from files costs no further system call.

Uses: files

```
func ReadFile(path string) Result[[]byte]
```

ReadFile reads a whole file.

Uses: files

```
func ReadTextFile(path string) Result[string]
```

ReadTextFile reads a whole file as a string, without a second copy.

Uses: files

```
func Readlink(path string) Result[string]
```

Readlink is what a symbolic link points to; Err if path is not one.

Uses: files

```
func Remove(path string) Result[void]
```

Remove deletes a file or an empty directory.

Uses: files

```
func RemoveAll(path string) Result[void]
```

RemoveAll removes a path and everything under it. A missing path is fine.

Uses: files

```
func Rename(oldPath string, newPath string) Result[void]
```

Rename moves a file, replacing newPath if it exists.

Uses: files

```
func Stat(path string) Result[FileInfo]
```

Stat describes a file, following symbolic links.

Uses: files

```
func Stderr() File
```

Stderr is standard error.

Uses: stdio

```
func Stdin() File
```

Stdin is standard input.

Uses: stdio

```
func Stdout() File
```

Stdout is standard output.

Uses: stdio

```
func Symlink(target string, path string) Result[void]
```

Symlink makes path a symbolic link to target.

Uses: files

```
func TempDir() string
```

TempDir is $TMPDIR, or /tmp.

Uses: env

```
func UserHomeDir() Result[string]
```

UserHomeDir is $HOME, or Err if that is not set.

Uses: env

```
func Walk(root string, visit func(string, FileInfo) WalkAction) Result[void]
```

Walk calls visit for root and everything under it, names in order, without
following symbolic links. The first error reading a directory ends the walk.

Uses: files

```
func WriteFile(path string, data []byte) Result[void]
```

WriteFile replaces the contents of the file at path with data, creating it
if needed.

Uses: files

```
func WriteTextFile(path string, data string) Result[void]
```

WriteTextFile is WriteFile for a string.

Uses: files

## Types

### DirEntry

```
type DirEntry struct {
	Name string
	// unexported fields
}
```

DirEntry is a name in a directory and what it stands for. A symbolic link is
itself, not what it points to.

```
func (e DirEntry) IsDir() bool
```

IsDir reports whether the entry is a directory.

```
func (e DirEntry) IsRegular() bool
```

IsRegular reports whether the entry is an ordinary file.

```
func (e DirEntry) IsSymlink() bool
```

IsSymlink reports whether the entry is a symbolic link.

### Error

```
type Error struct {
	Op string
	Path string
	Code int
	// unexported fields
}
```

Error is a failure the system reported: what was done, to which file, and the
system's error number.

```
func (e Error) Error() string
```

Error is the text of the error.

```
func (e Error) Kind() errors.Kind
```

Kind is NotFound, Denied, Exists, or Other.

### File

```
type File struct { /* unexported fields */ }
```

File is an open file. It is closed when dropped.

```
func (f mut File) Close() Result[void]
```

Close closes the file, reporting an error that dropping it would lose.

```
func (f File) Fd() int
```

Fd is the descriptor of an open file, or -1.

```
func (f File) IsTerminal() bool
```

IsTerminal reports whether the file is a terminal: time for colours.

```
func (f File) Map() Result[Mapped]
```

Map maps f read-only. An empty file maps to an empty Mapped.

The contents aren't a snapshot: a write to the file, by this program or
another, can change the bytes while they are borrowed. Copy what must stay
as it is, with string(m.Bytes()) or m.Bytes().clone().

Warning: do not truncate f while it is mapped. Touching a page beyond
the new end of file can kill the program with SIGBUS, bytes in the
last page past the new end may read as zero, and Len keeps reporting
the length the file had when it was mapped.

```
func (f File) Read(buf mut []byte) Result[int]
```

Read fills at most len(buf) bytes of buf; 0 means end of file.

```
func (f File) ReadAll() Result[[]byte]
```

ReadAll reads from the current position to the end.

```
func (f File) ReadAt(buf mut []byte, offset int) Result[int]
```

ReadAt fills buf from the given offset, whatever the current position. The
count is less than len(buf) only at the end of the file.

```
func (f File) ReadInto(p rawptr[byte], n int) int
```

ReadInto is __read for other std packages.

```
func (f File) Seek(offset int, whence int) Result[int]
```

Seek moves the current position and returns it, counted from the start.
whence is SeekStart, SeekCurrent or SeekEnd.

```
func (f File) Share() File
```

Share gives a second handle on the same open file, which stays open until
both are closed. bufio takes one, so the file you opened stays yours.

```
func (f File) Size() int
```

Size is the length of a regular file, 0 for anything else.

```
func (f File) Sync() Result[void]
```

Sync returns when what was written has reached the disk.

```
func (f File) SyncData() Result[void]
```

SyncData is Sync without what isn't needed to read the data back, such as the
time of the last change: fdatasync. On macOS it is Sync.

```
func (f File) Truncate(size int) Result[void]
```

Truncate cuts the file, or fills it with zeros, to size bytes.

```
func (f File) Write(data []byte) Result[int]
```

Write writes all of data and returns how many bytes that was.

```
func (f File) WriteAt(data []byte, offset int) Result[int]
```

WriteAt writes all of data at the given offset, whatever the current
position. The file must not have been opened with O_APPEND.

```
func (f File) WriteString(s string) Result[int]
```

WriteString is Write for a string.

### FileInfo

```
type FileInfo struct {
	Name string
	Size int
	IsDir bool
	Mode FileMode
	// unexported fields
}
```

FileInfo is what Stat and Lstat found out about a file.

```
func (i FileInfo) ModTime() time.Time
```

ModTime is when the contents were last changed.

### FileMode

```
type FileMode uint32
```

FileMode is Go's: permission bits and, above them, the kind of file.

```
func (m FileMode) IsDir() bool
```

IsDir reports whether m is the mode of a directory.

```
func (m FileMode) IsRegular() bool
```

IsRegular reports whether m is the mode of an ordinary file.

```
func (m FileMode) Perm() FileMode
```

Perm is the permission bits of m.

```
func (m FileMode) String() string
```

String is the form ls prints: "drwxr-xr-x".

### Mapped

```
type Mapped struct { /* unexported fields */ }
```

Mapped is a file mapped read-only into memory. It is unmapped when
dropped. Bytes is a window on the mapping, not a copy, so it lasts only
as long as this Mapped does.

The contents aren't a snapshot: a write to the file, by this program or
another, can change the bytes while they are borrowed. Copy what must stay
as it is, with string(m.Bytes()) or m.Bytes().clone().

Warning: do not truncate the file while it is mapped. Touching a page
beyond the new end of file can kill the program with SIGBUS, bytes in
the last page past the new end may read as zero, and Len keeps
reporting the length the file had when it was mapped.

```
func (m Mapped) AdviseSequential()
```

AdviseSequential tells the system the contents will be read once, front
to back, so it can read ahead. It is a hint and cannot fail the caller.

```
func (m Mapped) Bytes() &[]byte
```

Bytes is the mapped contents, borrowed from the mapping. A write to the
file can change them.

```
func (m Mapped) Len() int
```

Len is the length of the mapped contents.

### Signal

```
type Signal int
```

A Signal is received from a channel made by os/signal. Its number is Linux's
on every system.

```
func (s Signal) String() string
```

String names the signal, as Go does.

### WalkAction

```
type WalkAction enum {
	Continue
	SkipDir
	Stop
}
```

What Walk's function says to do next.
