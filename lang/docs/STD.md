# Standard library

Generated from the comments in `std/` by `UPDATE=1 go test ./doc`; don't edit.
The same text is printed by `alloyc doc <package>[.<symbol>]`.

- [args](#package-args)
- [bufio](#package-bufio)
- [errors](#package-errors)
- [fmt](#package-fmt)
- [math](#package-math)
- [os](#package-os)
- [path](#package-path)
- [prelude](#package-prelude)
- [rand](#package-rand)
- [sort](#package-sort)
- [strconv](#package-strconv)
- [strings](#package-strings)
- [sync](#package-sync)
- [testing](#package-testing)
- [time](#package-time)
- [unicode](#package-unicode)

## package args

Package args parses a command line: named flags with defaults, positional
arguments and a generated --help.

	p := args.New("greet", "Say hello")
	p.Int("n", 1, "how many times")
	p.Bool("loud", false, "shout")
	p.Usage("name...")
	cl := p.MustParse()
	n := cl.IntValue("n")

Flags are written -n 3, -n=3, --n 3 or --n=3. A bool flag takes no value
(-loud), or one after "=" (-loud=false). Flags and positional arguments may
be mixed. "--" ends the flags.

```
func New(name string, about string) Parser
```

New returns a parser for the program called name; about is one line saying
what it does.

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

```
func (p Parser) Parse(argv []string) Result[CommandLine]
```

Parse reads the arguments that follow the program name. -h and --help print
the help and exit with status 0, unless the program declares those flags.

```
func (p mut Parser) String(name string, def string, help string)
```

String declares a flag that takes text.

```
func (p mut Parser) Usage(positional string)
```

Usage describes the positional arguments in the help text.

## package bufio

Package bufio: buffered reading and writing of files.

```
func NewReader(f os.File) Reader
```

NewReader returns a Reader that reads from f. The caller's f stays open and
usable.

```
func NewScanner(f os.File) Scanner
```

NewScanner returns a Scanner that reads lines from f. The caller's f stays
open and usable.

```
func NewWriter(f os.File) Writer
```

NewWriter returns a buffered Writer on f. The caller's f stays open and
usable.

```
type Reader struct { /* unexported fields */ }
```

Reader reads lines as owned strings and reports errors.

```
func (r mut Reader) ReadLine() Result[Option[string]]
```

ReadLine gives the next line without its newline, or None at end of input.

```
type Scanner struct { /* unexported fields */ }
```

Scanner reads lines, or words after SplitWords. Text borrows from the
scanner's buffer, so it is gone at the next Scan; clone it to keep it.

```
func (s Scanner) Bytes() &[]byte
```

Bytes is the last line or word as bytes, borrowed from the buffer until the
next Scan.

```
func (s Scanner) Err() Option[error]
```

Err is the read error that stopped Scan, or None at a normal end of input.

```
func (s mut Scanner) Scan() bool
```

Scan advances to the next line (without its "\n" or "\r\n"). It returns false
at end of input.

```
func (s mut Scanner) SplitWords()
```

SplitWords makes Scan return words separated by white space instead of
lines.

```
func (s Scanner) Text() &string
```

Text is the last line or word, borrowed from the buffer until the next Scan.
Clone it to keep it.

```
type Writer struct { /* unexported fields */ }
```

Writer collects output and writes it in large pieces. It flushes when
dropped; call Flush to see errors.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes out what is buffered.

```
func (w mut Writer) Write(data []byte)
```

Write appends data to the buffer, writing it out when full.

```
func (w mut Writer) WriteByte(c byte)
```

WriteByte appends one byte.

```
func (w mut Writer) WriteString(s string)
```

WriteString appends s.

## package errors

Package errors.

```
func Is(e error, target error) bool
```

Is reports whether two errors have the same message.

```
func New(msg string) error
```

New returns an error with the given message.

```
func Wrap(e error, msg string) error
```

Wrap puts context in front of an error's message.

## package fmt

Package fmt formats text. The calls are expanded by the compiler, which checks
the verbs against the arguments, so no values are boxed at run time.
Verbs: %v %d %s %q %f %e %g %x %X %o %b %c %t %T, with width, precision and flags.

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

## package math

Package math. Operations LLVM knows are built in; the rest come from libm.

```
const Pi = 3.14159265358979323846264338327950288
```

Pi is the ratio of a circle's circumference to its diameter.

```
const E = 2.71828182845904523536028747135266250
```

E is the base of natural logarithms.

```
const Sqrt2 = 1.41421356237309504880168872420969808
```

Sqrt2 is the square root of 2.

```
const Ln2 = 0.693147180559945309417232121458176568
```

Ln2 is the natural logarithm of 2.

```
const MaxInt = 9223372036854775807
```

MaxInt is the largest int.

```
const MinInt = -9223372036854775808
```

MinInt is the smallest int.

```
const MaxInt32 = 2147483647
```

MaxInt32 is the largest int32.

```
const MinInt32 = -2147483648
```

MinInt32 is the smallest int32.

```
const MaxInt64 = 9223372036854775807
```

MaxInt64 is the largest int64.

```
const MinInt64 = -9223372036854775808
```

MinInt64 is the smallest int64.

```
const MaxUint32 = 4294967295
```

MaxUint32 is the largest uint32.

```
const MaxFloat64 = 1.79769313486231570814527423731704357e308
```

MaxFloat64 is the largest finite float64.

```
func Abs(x float64) float64
```

Abs returns x without its sign.

```
func Acos(x float64) float64
```

Acos returns the arccosine of x in radians.

```
func Asin(x float64) float64
```

Asin returns the arcsine of x in radians.

```
func Atan(x float64) float64
```

Atan returns the arctangent of x in radians.

```
func Atan2(y float64, x float64) float64
```

Atan2 returns the angle of the point (x, y) in radians, using both signs to
pick the quadrant.

```
func Cbrt(x float64) float64
```

Cbrt returns the cube root of x.

```
func Ceil(x float64) float64
```

Ceil rounds x up to a whole number.

```
func Cos(x float64) float64
```

Cos returns the cosine of x, which is in radians.

```
func Exp(x float64) float64
```

Exp returns e raised to x.

```
func FMA(a float64, b float64, c float64) float64
```

FMA returns a*b+c, rounding only once.

```
func Floor(x float64) float64
```

Floor rounds x down to a whole number.

```
func Hypot(x float64, y float64) float64
```

Hypot returns the square root of x*x+y*y without needless overflow.

```
func Inf(sign int) float64
```

Inf returns positive infinity if sign >= 0, else negative infinity.

```
func IsInf(x float64, sign int) bool
```

IsInf reports whether x is an infinity: positive if sign > 0, negative if
sign < 0, either if sign is 0.

```
func IsNaN(x float64) bool
```

IsNaN reports whether x is not a number.

```
func Log(x float64) float64
```

Log returns the natural logarithm of x.

```
func Log10(x float64) float64
```

Log10 returns the base 10 logarithm of x.

```
func Log2(x float64) float64
```

Log2 returns the base 2 logarithm of x.

```
func Max(a float64, b float64) float64
```

As in Go, an infinity of the wanted sign wins over NaN.

```
func Min(a float64, b float64) float64
```

Min returns the smaller of a and b; NaN if either is NaN, unless one is
negative infinity.

```
func Mod(x float64, y float64) float64
```

Mod returns the remainder of x/y, with the sign of x.

```
func NaN() float64
```

NaN returns a value that is not a number.

```
func Pow(x float64, y float64) float64
```

Pow returns x raised to y.

```
func Round(x float64) float64
```

Round rounds x to the nearest whole number, halves away from zero.

```
func Sin(x float64) float64
```

Sin returns the sine of x, which is in radians.

```
func Sqrt(x float64) float64
```

Sqrt returns the square root of x.

```
func Tan(x float64) float64
```

Tan returns the tangent of x, which is in radians.

```
func Trunc(x float64) float64
```

Trunc drops the fraction of x, rounding toward zero.

## package os

Package os: arguments, environment, files and directories.

```
func AppendFile(path string, data string) Result[void]
```

AppendFile adds data to the end of the file at path, creating it if needed.

```
func Args() []string
```

Args is the command line, the program's own name first.

```
func Create(path string) Result[File]
```

Create opens for writing, emptying the file.

```
func Exists(path string) bool
```

Exists reports whether there is a file or directory at path.

```
func Exit(code int)
```

Exit ends the program with the status code. Deferred calls are not run.

```
func Getenv(name string) Option[string]
```

Getenv is the value of an environment variable, or None if it is not set.

```
func Mkdir(path string) Result[void]
```

Mkdir makes one directory.

```
func MkdirAll(path string) Result[void]
```

MkdirAll makes a directory and any parents it needs.

```
func Open(path string) Result[File]
```

Open opens for reading.

```
func OpenAppend(path string) Result[File]
```

OpenAppend opens for writing at the end, creating the file if needed.

```
func ReadDir(path string) Result[[]string]
```

ReadDir lists the names in a directory, sorted.

```
func ReadFile(path string) Result[[]byte]
```

ReadFile reads a whole file.

```
func ReadTextFile(path string) Result[string]
```

ReadTextFile reads a whole file as a string, without a second copy.

```
func Remove(path string) Result[void]
```

Remove deletes a file or an empty directory.

```
func Rename(oldPath string, newPath string) Result[void]
```

Rename moves a file, replacing newPath if it exists.

```
func Stat(path string) Result[FileInfo]
```

Stat tells the size of what is at path and whether it is a directory.

```
func Stderr() File
```

Stderr is standard error.

```
func Stdin() File
```

Stdin is standard input.

```
func Stdout() File
```

Stdout is standard output.

```
func WriteFile(path string, data []byte) Result[void]
```

WriteFile replaces the contents of the file at path with data, creating it
if needed.

```
func WriteTextFile(path string, data string) Result[void]
```

WriteTextFile is WriteFile for a string.

```
type File struct { /* unexported fields */ }
```

File is an open file. It is closed when dropped.

```
func (f mut File) Close() Result[void]
```

Close closes the file, reporting an error that dropping it would lose.

```
func (f File) Read(buf mut []byte) Result[int]
```

Read fills at most len(buf) bytes of buf; 0 means end of file.

```
func (f File) ReadAll() Result[[]byte]
```

ReadAll reads from the current position to the end.

```
func (f File) ReadInto(p rawptr[byte], n int) int
```

ReadInto is __read for other std packages.

```
func (f File) Share() File
```

Share gives a second handle on the same open file, which stays open until
both are closed. bufio takes one, so the file you opened stays yours.

```
func (f File) Write(data []byte) Result[int]
```

Write writes all of data and returns how many bytes that was.

```
func (f File) WriteString(s string) Result[int]
```

WriteString is Write for a string.

```
type FileInfo struct {
	Size int
	IsDir bool
}
```

FileInfo is what Stat reports.

## package path

Package path handles slash separated file paths. Functions that only cut a
path return a borrowed window and allocate nothing.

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
func Join(a string, b string) string
```

Join puts a slash between two paths and cleans the result. An empty part is
left out.

## package prelude

The prelude is what every file has without an import: the built-in functions
and the methods of lists, strings, maps, options and results.

```
func append(xs []T, more ...T) []T
```

append adds values to a list, which it takes over and gives back: xs = append(xs, v).

```
func box(v T) *T
```

box moves a value to the heap.

```
func cap(x) int
```

cap is how many elements a list or channel holds without growing.

```
func close(ch chan T)
```

close ends a channel: receivers get what is left and then None.

```
func copy(dst mut []T, src []T) int
```

copy copies as many elements as fit and returns how many.

```
func delete(m mut map[K]V, key K)
```

delete removes a key from a map.

```
func len(x) int
```

len is the length of a string (in bytes), list, array, map or channel.

```
func make(T, size ...int) T
```

make creates a list, map or channel: make([]T, n), make(map[K]V), make(chan T, n).

```
func max(a, b T, more ...T) T
```

max is the greatest of its arguments.

```
func min(a, b T, more ...T) T
```

min is the least of its arguments.

```
func move(v T) T
```

move gives a value away explicitly.

```
func panic(msg string)
```

panic stops the program with a message and a stack trace.

```
func replace(place mut T, v T) T
```

replace puts v in a place and returns what was there.

```
func swap(a mut T, b mut T)
```

swap exchanges two places.

```
func atomic(v int) Atomic
```

atomic returns a new counter starting at v that tasks can share.

```
func cancelled() bool
```

cancelled reports whether the current task's scope has been cancelled.

```
func gen[T any](body own func(func(own T) bool)) Gen[T]
```

gen makes a generator from body, which calls yield once per value. yield
returns false when the consumer is gone, and body must then return.

	for v := range gen(own func(yield func(own int) bool) { _ = yield(1) }) { }

```
func mutex[T any](v own T) Mutex[T]
```

mutex puts v behind a lock that tasks can share; reach it with with.

```
func parallel[T any, U any](items []T, f func(T) U) []U
```

parallel applies f to every item on all CPUs and returns the results in
order. Workers take small chunks from a shared counter, so uneven items
still balance, and write straight into the result's storage.

```
func shared[T any](v own T) Shared[T]
```

shared puts v on the heap with a reference count, so several owners can read
it.

```
type Atomic struct {
	p rawptr[int]
}
```

Atomic is an int that tasks may read and change at the same time.

```
func (a Atomic) add(n int) int
```

add returns the new value.

```
func (a Atomic) cas(old int, new int) bool
```

cas sets the value to new if it is old, and reports whether it did.

```
func (a Atomic) load() int
```

load reads the value.

```
func (a Atomic) store(v int)
```

store sets the value.

```
type Chan[T any] struct {
	h rawptr[byte]
}
```

Chan is a channel, written chan T: tasks pass values through it.

```
func (c Chan[T]) clone() Chan[T]
```

clone gives another handle on the same channel.

```
func (c Chan[T]) close()
```

close ends the channel: receivers get what is left and then None. Closing
twice panics.

```
func (c Chan[T]) len() int
```

len is the number of values waiting in the channel.

```
func (c Chan[T]) recv() Option[T]
```

recv yields None once the channel is closed and empty.

```
func (c Chan[T]) send(v own T)
```

send moves v into the channel. In a cancelled scope it gives up and drops v.

```
type Gen[T any] struct {
	p rawptr[__GenBox[T]]
}
```

Gen is a generator: a function that yields values one at a time, as each is
asked for with next.

```
func (g mut Gen[T]) next() Option[T]
```

next runs the body to its next yield. None means it has returned.

```
type Map[K comparable, V any] struct {
	table rawptr[uint64]
	ents rawptr[__Entry[K, V]]
	mask uint64
	n int
	cap int
}
```

Map is a hash map, written map[K]V.

```
func (m mut Map[K, V]) clear()
```

clear removes every entry.

```
func (m Map[K, V]) clone() Map[K, V]
```

clone returns a copy with its own keys and values.

```
func (m Map[K, V]) get(k K) Option[&V]
```

get borrows the value of k, or returns None.

```
func (m mut Map[K, V]) get_mut(k K) Option[&mut V]
```

get_mut borrows the value of k for changing it, or returns None.

```
func (m Map[K, V]) get_or(k K, d own V) V
```

get_or returns a copy of the value of k, or d.

```
func (m Map[K, V]) has(k K) bool
```

has reports whether k is in the map.

```
func (m mut Map[K, V]) insert(k own K, v own V)
```

insert sets the value of k, replacing and dropping any old one.

```
func (m Map[K, V]) keys() []K
```

keys returns a copy of the keys, in the order a loop over the map visits
them.

```
func (m Map[K, V]) len() int
```

len is the number of entries.

```
func (m mut Map[K, V]) remove(k K) Option[V]
```

remove takes k out. The last entry moves into its place.

```
func (m Map[K, V]) values() []V
```

values returns a copy of the values, in the same order as keys.

```
type Mutex[T any] struct {
	p rawptr[__MutexBox[T]]
}
```

Mutex is a value behind a lock, which any number of tasks may use.

```
func (m Mutex[T]) with(f func(mut T))
```

with runs f while holding the lock.

```
type Option[T any] enum {
	None
	Some(T)
}
```

Option is a value that may be missing: None or Some(v).

```
func [T any, U any] (o own Option[T]) and_then(f func(T) Option[U]) Option[U]
```

and_then passes the value to f, which may itself return None.

```
func (o own Option[T]) expect(msg string) T
```

expect returns the value, and panics with msg on None.

```
func (o own Option[T]) getOrElse(d own T) T
```

getOrElse returns the value, or d on None.

```
func (o Option[T]) is_none() bool
```

is_none reports whether there is no value.

```
func (o Option[T]) is_some() bool
```

is_some reports whether there is a value.

```
func [T any, U any] (o own Option[T]) map(f func(T) U) Option[U]
```

map applies f to the value, if there is one.

```
func (o own Option[T]) ok_or(msg string) Result[T]
```

ok_or turns Some into Ok and None into an error with the message msg.

```
func (o own Option[T]) or(d own T) T
```

or returns the value, or d on None.

```
func (o own Option[T]) or_else(f func() T) T
```

or_else returns the value, or the result of f on None.

```
func (o mut Option[T]) take() Option[T]
```

take returns the value and leaves None behind.

```
func (o own Option[T]) unwrap() T
```

unwrap returns the value, and panics on None.

```
type Result[T any] enum {
	Ok(T)
	Err(error)
}
```

Result is the outcome of something that can fail: Ok(v) or Err(e).

```
func [T any, U any] (r own Result[T]) and_then(f func(T) Result[U]) Result[U]
```

and_then passes the value to f, which may fail in turn; an error is passed
on.

```
func (r own Result[T]) context(msg string) Result[T]
```

context puts msg in front of the error's message.

```
func (r own Result[T]) expect(msg string) T
```

expect returns the value, and panics with msg and the error on Err.

```
func (r own Result[T]) getOrElse(d own T) T
```

getOrElse returns the value, or d on an error.

```
func (r Result[T]) is_err() bool
```

is_err reports whether it failed.

```
func (r Result[T]) is_ok() bool
```

is_ok reports whether it succeeded.

```
func [T any, U any] (r own Result[T]) map(f func(T) U) Result[U]
```

map applies f to the value; an error is passed on.

```
func (r own Result[T]) map_err(f func(error) error) Result[T]
```

map_err applies f to the error; a value is passed on.

```
func (r own Result[T]) ok() Option[T]
```

ok returns the value as an Option, dropping the error.

```
func (r own Result[T]) or(d own T) T
```

or returns the value, or d on an error.

```
func (r own Result[T]) recover(f func(error) T) Result[T]
```

recover turns an error into a value using f.

```
func (r own Result[T]) unwrap() T
```

unwrap returns the value, and panics with the error's message on Err.

```
type Shared[T any] struct {
	p rawptr[__SharedBox[T]]
}
```

Shared is a read-only value with several owners, freed when the last one is
dropped.

```
func (s Shared[T]) clone() Shared[T]
```

clone gives another owner of the same value.

```
func (s Shared[T]) get() &T
```

get borrows the value.

```
type Task[T any] struct {
	h rawptr[byte]
}
```

Task is a running go call with a result.

```
func (t Task[T]) wait() T
```

wait blocks until the task is done and returns its result. A second wait
panics.

```
type error struct {
	msg string
}
```

error is a failure described by a message.

```
func (e error) message() &string
```

message is the text of the error.

```
func [T any] (s own []Result[T]) all_ok() Result[[]T]
```

all_ok returns every value, or the first error.

```
func [T any] (s own []Result[T]) partition() ([]T, []error)
```

partition moves the values and the errors out into two lists, keeping order.

```
func [T any] (s []T) all(f func(T) bool) bool
```

all reports whether pred holds for every element.

```
func [T any] (s []T) any(f func(T) bool) bool
```

any reports whether pred holds for some element.

```
func [T any] (s mut []T) append(v own T)
```

append adds v at the end.

```
func [T any] (s mut []T) clear()
```

clear drops every element and keeps the capacity.

```
func [T comparable] (s []T) contains(v T) bool
```

contains reports whether some element equals v.

```
func [T any] (s []T) each(f func(T))
```

each calls f with every element in order.

```
func [T any] (s mut []T) extend(xs []T)
```

extend appends a copy of every element of xs.

```
func [T any] (s []T) filter(pred func(T) bool) []T
```

filter returns a new list with copies of the elements for which pred holds.

```
func [T any] (s []T) first() Option[&T]
```

first borrows the first element, or returns None.

```
func [T any, U any] (s []T) fold(init own U, f func(U, T) U) U
```

fold combines the elements into one value, starting from init.

```
func [T any] (s []T) get(i int) Option[&T]
```

get borrows element i, or returns None if i is out of range.

```
func [T comparable] (s []T) index(v T) Option[int]
```

index is the position of the first element equal to v.

```
func [T any] (s mut []T) insert(i int, v own T)
```

insert puts v at position i, moving later elements up. It panics if i is out
of range.

```
func [T any] (s []T) last() Option[&T]
```

last borrows the last element, or returns None.

```
func [T any, U any] (s []T) map(f func(T) U) []U
```

map returns a new list of f applied to every element.

```
func [T any] (s mut []T) pop() Option[T]
```

pop removes and returns the last element, or returns None.

```
func [T any] (s mut []T) remove(i int) T
```

remove takes out element i and moves later elements down. It panics if i is
out of range.

```
func [T any] (s mut []T) reserve(extra int)
```

reserve makes room for extra more elements.

```
func [T any] (s mut []T) reverse()
```

reverse reverses the list in place.

```
func [T ordered] (s mut []T) sort()
```

sort puts the list in ascending order. The order of equal elements is not
kept.

```
func [T any] (s mut []T) sort_by(less func(T, T) bool)
```

sort_by orders the list with less. The order of equal elements is not kept.

```
func [T any] (s mut []T) truncate(keep int)
```

truncate drops the elements after the first keep.

```
func (s []string) join(sep string) string
```

join concatenates with sep between elements, in one allocation.

```
func (s mut string) append(t string)
```

append is s += t.

## package rand

Package rand: random numbers. Rand is xoshiro256++, fast and good for
simulations and games, not for secrets. Use Secure and SecureIntn for keys,
tokens and passwords: they ask the operating system every time.

```
func New(seed uint64) Rand
```

New gives the same sequence for the same seed.

```
func NewSeeded() Rand
```

NewSeeded takes its seed from the operating system.

```
func Secure(buf mut []byte)
```

Secure fills buf with random bytes from the operating system.

```
func SecureIntn(n int) int
```

SecureIntn is Intn with operating system randomness. n must be positive.

```
func Shuffle[T any](r mut Rand, xs mut []T)
```

Shuffle puts xs in random order.

```
type Rand struct { /* unexported fields */ }
```

Rand is the state of a random number generator.

```
func (r mut Rand) Bool() bool
```

Bool returns true or false with equal chance.

```
func (r mut Rand) Float64() float64
```

Float64 is in [0, 1).

```
func (r mut Rand) Intn(n int) int
```

Intn gives a number in [0, n), each equally likely. n must be positive.

```
func (r mut Rand) Range(lo int, hi int) int
```

Range gives a number in [lo, hi).

```
func (r mut Rand) Uint64() uint64
```

Uint64 returns 64 random bits.

## package sort

Package sort. Lists also have sort() and sort_by(less).

```
func By[T any](xs mut []T, less func(T, T) bool)
```

By sorts xs in the order given by less. The order of equal elements is not
kept.

```
func Float64s(xs mut []float64)
```

Float64s sorts xs in ascending order.

```
func Ints(xs mut []int)
```

Ints sorts xs in ascending order.

```
func IsSorted[T ordered](xs []T) bool
```

IsSorted reports whether xs is in ascending order.

```
func Search[T ordered](xs []T, x T) int
```

Search returns where x is or would be inserted in the sorted list.

```
func Strings(xs mut []string)
```

Strings sorts xs in ascending byte order.

## package strconv

Package strconv converts between strings and numbers.

```
func Atoi(s string) Result[int]
```

Atoi parses a decimal whole number.

```
func FormatBool(b bool) string
```

FormatBool returns "true" or "false".

```
func FormatFloat(v float64, format byte, prec int, bits int) string
```

FormatFloat formats v as Go does: format is 'f', 'e' or 'g' and friends,
prec the number of digits (-1 for the fewest that read back the same), bits
32 or 64.

```
func FormatInt(i int, base int) string
```

FormatInt formats i in the given base.

```
func FormatUint(i uint, base int) string
```

FormatUint formats i in the given base.

```
func Itoa(i int) string
```

Itoa formats i in decimal.

```
func ParseBool(s string) Result[bool]
```

ParseBool accepts 1, t, T, true, TRUE, True and 0, f, F, false, FALSE,
False.

```
func ParseFloat(s string, bits int) Result[float64]
```

ParseFloat parses a floating point number of 32 or 64 bits.

```
func ParseInt(s string, base int, bits int) Result[int]
```

ParseInt parses a whole number in the given base (0 takes it from the
prefix) that fits in bits bits.

```
func Quote(s string) string
```

Quote returns s as a double-quoted literal with escapes.

## package strings

Package strings. Functions that only cut a string down return a borrowed
window (&string) and allocate nothing.

```
func Contains(s string, sub string) bool
```

Contains reports whether sub occurs in s.

```
func ContainsAny(s string, chars string) bool
```

ContainsAny reports whether any rune of chars occurs in s.

```
func ContainsRune(s string, r rune) bool
```

ContainsRune reports whether r occurs in s.

```
func Count(s string, sub string) int
```

Count counts non-overlapping occurrences; an empty sub counts runes + 1.

```
func EqualFold(a string, b string) bool
```

EqualFold reports whether a and b are equal when case is ignored.

```
func Fields(s string) []string
```

Fields splits around runs of white space.

```
func HasPrefix(s string, prefix string) bool
```

HasPrefix reports whether s starts with prefix.

```
func HasSuffix(s string, suffix string) bool
```

HasSuffix reports whether s ends with suffix.

```
func Index(s string, sub string) int
```

Index is the byte position of the first sub in s, or -1.

```
func IndexAny(s string, chars string) int
```

IndexAny is the byte position of the first rune of s that is in chars, or
-1.

```
func IndexByte(s string, c byte) int
```

IndexByte is the position of the first byte c in s, or -1.

```
func IndexRune(s string, r rune) int
```

IndexRune is the byte position of the first r in s, or -1.

```
func Join(elems []string, sep string) string
```

Join concatenates elems with sep between them.

```
func LastIndex(s string, sub string) int
```

LastIndex is the byte position of the last sub in s, or -1.

```
func Repeat(s string, count int) string
```

Repeat returns s written count times. It panics if count is negative.

```
func Replace(s string, old string, new string, n int) string
```

Replace replaces the first n occurrences of old; n < 0 means all.

```
func ReplaceAll(s string, old string, new string) string
```

ReplaceAll returns s with every old replaced by new.

```
func Split(s string, sep string) []string
```

Split cuts s at every sep.

```
func SplitN(s string, sep string, n int) []string
```

SplitN splits around sep into at most n parts; n < 0 means all.

```
func ToLower(s string) string
```

ToLower returns s in lower case.

```
func ToUpper(s string) string
```

ToUpper returns s in upper case.

```
func Trim(s string, cutset string) &string
```

Trim cuts the runes in cutset off both ends.

```
func TrimLeft(s string, cutset string) &string
```

TrimLeft cuts the runes in cutset off the start.

```
func TrimPrefix(s string, prefix string) &string
```

TrimPrefix returns s without prefix, or all of s if it does not start with
it.

```
func TrimRight(s string, cutset string) &string
```

TrimRight cuts the runes in cutset off the end.

```
func TrimSpace(s string) &string
```

TrimSpace cuts white space off both ends.

```
func TrimSuffix(s string, suffix string) &string
```

TrimSuffix returns s without suffix, or all of s if it does not end with it.

```
type Builder struct { /* unexported fields */ }
```

Builder builds a string piece by piece. Its zero value is ready to use.

```
func (b own Builder) Build() string
```

Build turns the builder into its string without copying.

```
func (b mut Builder) Grow(n int)
```

Grow makes room for n more bytes.

```
func (b Builder) Len() int
```

Len is the number of bytes written.

```
func (b mut Builder) Reset()
```

Reset empties the builder and keeps its space.

```
func (b Builder) String() string
```

String copies the contents out.

```
func (b Builder) View() &string
```

View borrows the contents without copying.

```
func (b mut Builder) Write(p []byte)
```

Write appends bytes.

```
func (b mut Builder) WriteByte(c byte)
```

WriteByte appends one byte.

```
func (b mut Builder) WriteRune(r rune)
```

WriteRune appends r encoded as UTF-8.

```
func (b mut Builder) WriteString(s string)
```

WriteString appends s.

## package sync

Package sync. Mutex, Atomic, channels and tasks are built in.

```
func NewRWMutex[T any](v own T) RWMutex[T]
```

NewRWMutex puts v behind a readers-writer lock.

```
func NewSemaphore(n int) Semaphore
```

NewSemaphore returns a semaphore with n permits.

```
func NumCPU() int
```

NumCPU is the number of CPUs the program can use.

```
func TryParallel[T any, U any](items []T, f func(T) Result[U]) Result[[]U]
```

TryParallel runs f on every item, each in its own task, and returns the
results in order. The first Err cancels the other tasks and is the result,
once they have all returned.

```
func Yield()
```

Yield lets other tasks run.

```
type RWMutex[T any] struct { /* unexported fields */ }
```

RWMutex guards a value that many may read at once or one may write. Like
Mutex, don't lock it again from inside Read or Write.

```
func (m RWMutex[T]) Read(f func(T))
```

Read runs f while holding the lock for reading; other readers may run too.

```
func (m RWMutex[T]) Write(f func(mut T))
```

Write runs f while holding the lock alone, so f may change the value.

```
type Semaphore struct { /* unexported fields */ }
```

Semaphore bounds how many tasks are inside With or between Acquire and
Release.

```
func (s Semaphore) Acquire() bool
```

Acquire waits for a permit. False means the task was cancelled while waiting
and holds none.

```
func (s Semaphore) Release()
```

Release gives back a permit taken with Acquire.

```
func (s Semaphore) With(f func()) bool
```

With runs f holding a permit. False means f did not run: see Acquire.

## package testing

Package testing is what "alloyc test" runs. A test is a function
func TestX(t mut testing.T) in a file whose name ends in _test.alloy.

Error and Errorf record a failure and go on. Fatal and Fatalf record it and
end that test at once: each test runs in a process of its own, and deferred
calls are not run.

A benchmark is a function func BenchX(b mut testing.B) that does the thing
being timed b.N times; "alloyc test -bench ." finds b.N and prints the time of
one round. Give results to testing.Keep, or the optimiser may drop the work,
and take constant sizes through testing.Opaque, or it may do the work while
compiling.

	func BenchSum(b mut testing.B) {
		for i := 0; i < b.N; i++ {
			testing.Keep(sum(testing.Opaque(1000)))
		}
	}

```
func Keep[T any](v T)
```

Keep makes the optimiser treat v as used, at no other cost.

```
func Opaque(v int) int
```

Opaque returns v in a way the optimiser can't see through, so that work on
it is not done at compile time.

```
func RunBenchmark(name string, nanos string, f func(mut B))
```

RunBenchmark is what "alloyc test" calls: it runs f with a growing N until a
run takes nanos nanoseconds, then prints the time of one round.

```
type B struct {
	N int
	// unexported fields
}
```

B is the state of one running benchmark.

```
func (b mut B) Error(msg string)
```

Error prints msg and marks the benchmark as failed; it goes on.

```
func (b mut B) Fatal(msg string)
```

Fatal prints msg and ends the benchmark at once as failed.

```
func (b mut B) Log(msg string)
```

Log prints msg.

```
func (b mut B) ResetTimer()
```

ResetTimer forgets the time counted so far.

```
func (b mut B) SetBytes(n int)
```

SetBytes says how many bytes one round handles, to have MB/s printed too.

```
func (b mut B) StartTimer()
```

StartTimer counts the time from here. The timer runs when a benchmark starts.

```
func (b mut B) StopTimer()
```

StopTimer leaves what follows out of the time, such as making test data.

```
type T struct { /* unexported fields */ }
```

T is the state of one running test.

```
func (t mut T) Error(msg string)
```

Error prints msg and marks the test as failed; the test goes on.

```
func (t mut T) Fail()
```

Fail marks the test as failed; the test goes on.

```
func (t mut T) FailNow()
```

FailNow ends the test at once as failed.

```
func (t T) Failed() bool
```

Failed reports whether the test has failed.

```
func (t mut T) Fatal(msg string)
```

Fatal prints msg and ends the test at once as failed.

```
func (t mut T) Log(msg string)
```

Log prints msg.

## package time

Package time. A Duration is a count of nanoseconds.

```
const Nanosecond Duration = 1
```

Nanosecond is the unit of Duration.

```
const Microsecond Duration = 1000
```

Microsecond is a thousand nanoseconds.

```
const Millisecond Duration = 1000000
```

Millisecond is a thousand microseconds.

```
const Second Duration = 1000000000
```

Second is a thousand milliseconds.

```
const Minute Duration = 60000000000
```

Minute is sixty seconds.

```
const Hour Duration = 3600000000000
```

Hour is sixty minutes.

```
func After(d Duration) chan Time
```

After returns a channel that yields the time once, after d. It costs one
allocation and no task.

```
func Now() Time
```

Now is the current time.

```
func Since(t Time) Duration
```

Since is the time that has passed since t.

```
func Sleep(d Duration)
```

Sleep pauses the current task for at least d.

```
func WithTimeout[T any](d Duration, f func() T) Result[T]
```

WithTimeout runs f in a task. If d passes first, f is cancelled (its blocking
calls return early and cancelled() is true) and the result is an error, once f
has returned.

```
type Duration int
```

Duration is a length of time in nanoseconds.

```
func (d Duration) Milliseconds() int
```

Milliseconds is d as a whole number of milliseconds.

```
func (d Duration) Seconds() float64
```

Seconds is d as a number of seconds.

```
func (d Duration) String() string
```

String prints a Duration as Go does: 1.5s, 2m3s, 450ms.

```
type Time struct { /* unexported fields */ }
```

Time is a moment, as read by Now.

```
func (t Time) Sub(u Time) Duration
```

Sub is the time from u to t.

```
func (t Time) Unix() int
```

Unix is t in seconds since 1970 UTC.

```
func (t Time) UnixMilli() int
```

UnixMilli is t in milliseconds since 1970 UTC.

```
func (t Time) UnixNano() int
```

UnixNano is t in nanoseconds since 1970 UTC.

## package unicode

Package unicode classifies runes. Draft 0 knows ASCII fully; of the rest it
knows the Latin-1, Greek and Cyrillic letters.

```
func IsDigit(r rune) bool
```

IsDigit reports whether r is a decimal digit.

```
func IsLetter(r rune) bool
```

IsLetter reports whether r is a letter.

```
func IsLower(r rune) bool
```

IsLower reports whether r is a lower case letter.

```
func IsPunct(r rune) bool
```

IsPunct reports whether r is punctuation.

```
func IsSpace(r rune) bool
```

IsSpace reports whether r is white space.

```
func IsUpper(r rune) bool
```

IsUpper reports whether r is an upper case letter.

```
func ToLower(r rune) rune
```

ToLower returns r in lower case.

```
func ToUpper(r rune) rune
```

ToUpper returns r in upper case.
