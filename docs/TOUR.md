# A tour of Alloy for Go programmers

Alloy looks like Go, but it has no garbage collector, no `nil` and no data
races. The compiler finds the owner of every value and frees it when the owner
goes away. [SPEC.md](SPEC.md) is the full definition.

Every `go` block on this page is built and run by the test suite. A block that
begins with `// error:` must fail to compile with that message.

## What is the same

Packages and imports, `func`, methods, `struct`, `if`, `for`, `range`,
`switch`, `defer`, slices, maps, `const` with `iota`, goroutines, channels,
`select` and `fmt`.

```go
package main

import (
	"fmt"
	"strings"
)

type Color int

const (
	Red Color = iota
	Green
)

func (c Color) String() string {
	if c == Red {
		return "red"
	}
	return "green"
}

func main() {
	groups := map[int][]string{}
	for _, w := range strings.Fields("to be or not to be that is") {
		groups[len(w)] = append(groups[len(w)], w.clone())
	}
	for n, words := range groups {
		fmt.Printf("%d: %s\n", n, strings.Join(words, " "))
	}
	fmt.Println(Green, Red)
}
```

```text
2: to be or to be is
3: not
4: that
green red
```

`range` over a map goes in insertion order (as long as nothing was removed),
not in random order.

## What is different

| Go | Alloy |
|---|---|
| `nil` | `Option[T]`: `None` or `Some(x)` |
| `(T, error)` | `Result[T]`: `Ok(x)` or `Err(e)` |
| `if err != nil { return err }` | `x := f()?` |
| `v, ok := m[k]` | `if Some(v) := m[k] { }` or `m.get_or(k, d)` |
| `*T` parameters | `x T` reads, `x mut T` changes, `x own T` takes |
| `sync.WaitGroup` | `scope { }` |
| `errors.Is(err, fs.ErrNotExist)` | `errors.Is(e, NotFound)` |
| `errors.As(err, &x)` | `if x os.Error := e { }` |
| `switch v := x.(type)` | `match x { v T => .. }`; closed sets: `enum` |
| package variables | none; `const` only |

`m[k]` is an `Option`, so printing a missing key prints `None`. `m[k] += 1` and
`m[k] = append(m[k], v)` start from zero or an empty list, as in Go.

`os.Args`, `os.Stdin` and `os.Stdout` work as they do in Go.

## Ownership in one page

Every value has one owner. When the owner goes out of scope, the value is freed.

- Numbers, bools, and structs or arrays made only of them are **copied**.
- Strings, lists, maps and most structs **move**. After `b := a`, `a` is gone.
- A parameter **borrows** by default: the function can read, the caller keeps
  the value. `mut` lets the function change it. `own` hands it over. Call sites
  need no `&`.
- Reading a part (`x := s.name`, `for _, v := range xs`) borrows it. To keep
  it, or to store it somewhere else, write `.clone()`. A list you are done with
  can be emptied instead: `for _, v := range move(xs)` gives you each element.
- Slicing (`xs[a:b]`, `s[i:j]`) is a borrowed window. It copies nothing and
  cannot be appended to.
- While a borrow is still going to be used, the source cannot be changed.

```go
package main

import "fmt"

type User struct {
	name string
	tags []string
}

func describe(u User) {
	fmt.Println(u.name, u.tags)
}

func tag(u mut User, t string) {
	u.tags.append(t.clone())
}

func keep(all mut []User, u own User) {
	all.append(u)
}

func main() {
	u := User{name: "Ann"}
	tag(u, "admin")
	describe(u)

	all := []User{}
	keep(all, u)

	name := all[0].name.clone()
	all[0].name = "Bo"
	fmt.Println(name, all[0].name)
}
```

```text
Ann [admin]
Ann Bo
```

A struct can hold a borrow too: write `&string` for the type of the field. That
saves copies in a parser, say. The struct then counts as a borrow itself, so the
text must stay as it is for as long as the tokens are used. You write nothing
else: the compiler sees that `next` borrows the text and not the parser.

```go
package main

import "fmt"

type Token struct {
	text &string
}

type Parser struct {
	src &string
	pos int
}

func (p mut Parser) next() Token {
	start := p.pos
	for p.pos < len(p.src) && p.src[p.pos] != ' ' {
		p.pos++
	}
	t := Token{text: p.src[start:p.pos]}
	p.pos++
	return t
}

func main() {
	text := "let x"
	p := Parser{src: text}
	a := p.next()
	b := p.next()
	fmt.Println(a.text, b.text)
}
```

```text
let x
```

For something that has to outlive the text, keep a copy made with `.clone()`.

## Errors

A function that can fail returns `Result[T]`. `?` returns the error to the
caller. `errorf` makes an error. `Result[void]` is for functions with nothing to
return.

```go
package main

import (
	"fmt"
	"strconv"
)

func sum(words []string) Result[int] {
	total := 0
	for _, w := range words {
		n := strconv.Atoi(w)?
		if n < 0 {
			return Err(errorf("%d is negative", n))
		}
		total += n
	}
	return Ok(total)
}

func main() {
	match sum([]string{"1", "2"}) {
		Ok(n) => fmt.Println("sum", n)
		Err(e) => fmt.Println("error:", e)
	}
	if Err(e) := sum([]string{"x"}) {
		fmt.Println("error:", e)
	}
	fmt.Println(sum([]string{"-1"}).or(0))
}
```

```text
sum 3
error: strconv.Atoi: parsing "x": invalid syntax
0
```

An error can also be a value of a type of yours: anything with a method
`Error() string`. The caller asks which one it is with a type pattern, and gets
its fields. `context` puts text in front on the way out and doesn't change what
the error is.

```go
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type BadLine struct {
	File string
	Line int
}

func (b BadLine) Error() string {
	return fmt.Sprintf("%s:%d: not a setting", b.File, b.Line)
}

func parse(file string, text string) Result[int] {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		n++
		if !strings.Contains(line, "=") {
			return Err(BadLine{File: file.clone(), Line: n})
		}
	}
	return Ok(n)
}

func load(file string) Result[int] {
	text := os.ReadTextFile(file)?
	return parse(file, text)
}

func report(r own Result[int]) {
	match r.context("start") {
		Ok(n)  => fmt.Println(n, "settings")
		Err(e) => match e {
			b BadLine                              => fmt.Println("fix line", b.Line, "of", b.File)
			x os.Error if errors.Is(e, NotFound) => fmt.Println("create", x.Path)
			_                                      => fmt.Println(e)
		}
	}
}

func main() {
	report(parse("a.conf", "x=1\ny=2"))
	report(parse("b.conf", "x=1\noops"))
	report(load("/no/such.conf"))
	report(Err(errorf("no luck")))
}
```

```text
2 settings
fix line 2 of b.conf
create /no/such.conf
start: no luck
```

- `errors.Is(e, NotFound)` asks what sort of failure it is, whichever package the
  error came from. Others are `Denied`, `Exists`, `Timeout`, `Cancelled`, `Closed`,
  `EOF` and `TooLarge`.
- For one type, `if b BadLine := e { .. }` is shorter than a `match`. Inside a
  longer condition, `errors.Has[BadLine](e)` tests the type.
- `errorf("reading %s: %w", file, e)` keeps what `e` is, as `context` does. `%v`
  puts in only its text.
- Pass the value itself, not `&BadLine{..}`: an error has a box of its own. Its
  type must be one that can be cloned, so it can't hold an open file.

[`examples/errors.alloy`](../examples/errors.alloy) shows every way to ask.

`func main() Result[void]` is allowed: an `Err` prints the error and exits with
status 1. A `Result` that nothing looks at is a compile error; write `_ = f()`
to drop it on purpose.

A panic (index out of range, `unwrap` of `None`, `panic(..)`) prints the file
and line and exits with status 2. There is no `recover`.

## enum and match

```go
package main

import "fmt"

type Shape enum {
	Circle(float64)
	Rect(float64, float64)
	Empty
}

func area(s Shape) float64 {
	return match s {
		Circle(r) => 3.14 * r * r
		Rect(w, h) if w == h => w * w
		Rect(w, h) => w * h
		Empty => 0.0
	}
}

func main() {
	shapes := []Shape{Shape.Circle(1.0), Shape.Rect(2.0, 3.0), Shape.Empty}
	for _, s := range shapes {
		fmt.Printf("%.2f %v\n", area(s), s)
	}
}
```

```text
3.14 Circle(1)
6.00 Rect(2, 3)
0.00 Empty
```

A `match` must cover every case. Arms are separated by newlines or commas.
`switch` works as in Go, without `fallthrough`.

Structs can be taken apart too, in a `match` or a declaration. `..` stands for
the fields you don't name.

```go
package main

import "fmt"

type User struct {
	Name string
	Age  int
	Tags []string
}

func kind(u User) string {
	return match u {
		User{Name: "root", ..} => "admin"
		User{Age: a, ..} if a < 18 => "minor"
		_ => "user"
	}
}

func main() {
	u := User{Name: "Ann", Age: 12, Tags: []string{"new"}}
	fmt.Println(kind(u))
	User{Name: name, Tags: tags, ..} := move(u)
	fmt.Println(name, tags)
}
```

```text
minor
Ann [new]
```

## Interfaces

A type satisfies an interface by having its methods, as in Go. A function with
an interface parameter is compiled for each type it is called with, so the call
costs nothing. A list of interface values holds boxes with a method table. A
`match` looks at the type inside, and at whether it has another interface.

```go
package main

import "fmt"

type Shape interface {
	Area() int
}

type Named interface {
	Name() string
}

type Square struct {
	Side int
}

type Room struct {
	Title string
	Size  int
}

func (s Square) Area() int { return s.Side * s.Side }
func (r Room) Area() int { return r.Size }
func (r Room) Name() string { return "the " + r.Title }

func describe(s Shape) string {
	return match s {
		q Square => fmt.Sprint("a square of side ", q.Side)
		n Named => n.Name()
		_ => "something"
	}
}

func main() {
	shapes := []Shape{Square{3}, Room{"kitchen", 12}}
	for _, s := range shapes {
		fmt.Println(describe(s), s.Area())
	}
	if r Room := shapes[1] {
		fmt.Println(r.Title)
	}
}
```

```text
a square of side 3 9
the kitchen 12
kitchen
```

## Functions in functions

A func literal can leave out what the place it is used in tells already, and
`=> expr` stands for a body that returns `expr`. A function that calls itself
gets a name.

```go
package main

import "fmt"

func main() {
	xs := []int{1, 2, 3, 4}
	even := xs.filter(func(x) => x%2 == 0)
	fmt.Println(even.map(func(x) => fmt.Sprint(x, "!")))
	fmt.Println(xs.fold(0.5, func(sum, x) => sum + float64(x)))

	calls := 0
	func fib(n int) int {
		calls++
		if n < 2 {
			return n
		}
		return fib(n-1) + fib(n-2)
	}
	fmt.Println(fib(10), calls)
}
```

```text
[2! 4!]
10.5
55 177
```

## Embedding

Structs and interfaces embed as in Go: the fields and methods of an embedded
struct count as the outer one's, and so it satisfies the same interfaces.

```go
package main

import "fmt"

type Counter struct {
	N int
}

func (c mut Counter) Add() { c.N++ }

type Adder interface {
	mut Add()
}

type Page struct {
	Counter
	Title string
}

func twice(a mut Adder) {
	a.Add()
	a.Add()
}

func main() {
	p := Page{Counter: Counter{N: 1}, Title: "home"}
	p.Add()
	twice(p)
	fmt.Println(p.N, p.Title)
}
```

```text
4 home
```

## Concurrency

`go f()` starts a task. Unlike Go, tasks cannot outlive the function that
started them: the function waits for them. `scope { }` waits earlier. That is
what lets a task borrow local variables, and the borrow rules stop two tasks
from writing the same value.

```go
package main

import "fmt"

func square(n int) int {
	return n * n
}

func fill(xs mut []int, v int) {
	for i := range xs {
		xs[i] = v
	}
}

func main() {
	// A task has a result.
	t := go square(7)
	fmt.Println(t.wait())

	// Channels: <-ch is an Option, None once closed and empty.
	jobs := make(chan int, 10)
	results := make(chan int, 10)
	scope {
		for w := 0; w < 4; w++ {
			go func() {
				for n := range jobs {
					results <- square(n)
				}
			}()
		}
		for i := range 10 {
			jobs <- i
		}
		close(jobs)
	}
	close(results)
	total := 0
	for r := range results {
		total += r
	}
	fmt.Println(total)

	// State shared between tasks goes in a Mutex or an Atomic.
	words := mutex([]string{})
	hits := atomic(0)
	scope {
		for i := range 5 {
			go func() {
				hits.add(1)
				words.with(func(w mut []string) {
					w.append(fmt.Sprint(i))
				})
			}()
		}
	}
	words.with(func(w mut []string) {
		w.sort()
		fmt.Println(hits.load(), w)
	})

	// parallel maps over a list on every CPU and keeps the order.
	fmt.Println(parallel([]int{1, 2, 3}, square))

	// Tasks can change parts of one list that don't overlap.
	xs := make([]int, 6)
	scope {
		for w := range xs.chunks_mut(2) {
			go fill(w, 7)
		}
	}
	parallel_mut(xs, func(x) { x++ })
	fmt.Println(xs)
}
```

```text
49
285
5 [0 1 2 3 4]
[1 4 9]
[8 8 8 8 8 8]
```

## Command-line programs

`args` replaces Go's `flag`. Much of Go's standard library is here under the
same names: `fmt strings strconv os io bufio path unicode math rand time sort
errors sync testing log` and those in the sections below. The
[standard library reference](std/) lists everything, and
`alloyc doc strings.Cut` prints one entry.

```go
package main

import (
	"args"
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	p := args.New("count", "Count lines that contain a word.")
	p.Usage("[file]")
	p.String("word", "a", "what to look for")
	p.Bool("v", false, "print the lines too")
	cl := p.MustParse()

	in := os.Stdin
	if rest := cl.Args(); len(rest) > 0 {
		in = os.Open(rest[0]).unwrap()
	}
	sc := bufio.NewScanner(in)
	n := 0
	for sc.Scan() {
		if strings.Contains(sc.Text(), cl.StringValue("word")) {
			n++
			if cl.BoolValue("v") {
				fmt.Println(sc.Text())
			}
		}
	}
	fmt.Println(n)
}
```

```text
0
```

`sc.Text()` borrows from the scanner and is gone at the next `Scan`; clone it to
keep it. Programs in [../examples](../examples) show more.

## Networking

`net` has TCP, UDP and Unix sockets; `http` a server and client for HTTP/1.1
and, over TLS, HTTP/2. A
call that waits parks its task, so a connection costs a task and no thread.
Sockets close when dropped.

```go
package main

import (
	"fmt"
	"http"
	"net"
)

func main() Result[void] {
	srv := http.NewServer()
	srv.Handle("GET /hello/{name}", func(r http.Request, w mut http.ResponseWriter) Result[void] {
		fmt.Fprintf(&w, "hello, %s", r.Param("name"))
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")? // port 0: pick a free one
	stop := make(chan bool, 1)
	scope {
		t := go srv.ServeUntil(l, stop) // one task for each connection
		res := http.Get("http://" + l.Addr() + "/hello/gopher")?
		fmt.Println(res.Status, res.Text())
		stop <- true
		t.wait()?
	}
	return Ok()
}
```

```text
200 hello, gopher
```

The client asks for gzip and decompresses what comes, within `MaxBodyBytes` of
decompressed body; set your own `Accept-Encoding` to get the bytes as sent. A
server compresses only if `srv.Compress` is set: see the field's comment for
what it leaves alone, and when not to set it.

A handler that returns `Err` answers 500 and logs the message. A panic in a
handler ends the program, as anywhere else: there is no `recover`. With
`srv.ContainPanics = true` it answers 500 and ends only that request, at a price:
see [CONCURRENCY.md](CONCURRENCY.md#panics-in-handlers).

`http.Get("https://..")` works too, and `srv.ListenAndServeTLS(addr, "cert.pem",
"key.pem")` serves https. Both use the system's OpenSSL 3, loaded at the first
use. The https server also speaks HTTP/2 to clients that ask for it, unless
`srv.HTTP2 = false`: the handlers are the same, and one connection carries many
requests at once, each in a task of its own. A client asks for it with
`c.HTTP2 = true`, and then its tasks share a connection to each host.
`crypto/tls` has `Dial`, `Listen` and `Config` for other protocols. A client
checks the server's certificate and name; to trust an authority of your own:

```go
package main

import (
	"crypto/tls"
	"fmt"
	"http"
	"os"
)

func get(url string, authority string) Result[string] {
	pool := tls.SystemCertPool()
	pool.AppendCertsFromPEM(os.ReadFile(authority)?)?
	c := http.NewClient()
	c.TLS.RootCAs = Some(pool)
	return Ok(c.Get(url)?.Text())
}

func main() {
	fmt.Println(get("https://localhost:8443/", "no-such-file.pem").is_err())
}
```

```text
true
```

`Request.Body`, `Response.Body` and `ClientRequest.Body` hold a whole body in
memory. For a large one, read and write it as it goes. A `HandleStream` route
gets the request body as an `io.Reader`, `Client.Upload` sends a request body
from one, and the `StreamResponse` that it and `Client.Open` give is one:

```go
package main

import (
	"fmt"
	"http"
	"io"
	"net"
	"os"
)

func main() Result[void] {
	srv := http.NewServer()
	srv.HandleStream("PUT /files/{name}", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		body.SetLimit(4 << 30) // MaxBodyBytes, 10 MB, unless changed
		f := os.Create("upload.tmp")?
		defer f.Close()
		n := io.Copy(f, body)? // an Err if the body is cut short
		fmt.Fprintf(&w, "stored %d bytes", n)
		return Ok()
	})
	srv.HandleStream("GET /files/{name}", func(r http.Request, body mut http.BodyReader, w mut http.ResponseWriter) Result[void] {
		f := os.Open("upload.tmp")?
		defer f.Close()
		io.Copy(w, f)?
		return Ok()
	})
	l := net.Listen("tcp", "127.0.0.1:0")?
	url := "http://" + l.Addr() + "/files/notes"
	stop := make(chan bool, 1)
	os.WriteFile("notes.txt", []byte("piece by piece\n"))?
	scope {
		t := go srv.ServeUntil(l, stop)
		c := http.NewClient()

		source := os.Open("notes.txt")?
		// The length, or -1 to send it in chunks.
		up := c.Upload(http.NewRequest("PUT", url), source, -1)?
		fmt.Println(string(io.ReadAll(up)?))

		down := c.Open(http.NewRequest("GET", url))?
		out := os.Create("copy.txt")?
		fmt.Println(down.Status, io.Copy(out, down)?)

		stop <- true
		t.wait()?
	}
	os.Remove("upload.tmp")?
	os.Remove("notes.txt")?
	os.Remove("copy.txt")?
	return Ok()
}
```

```text
stored 15 bytes
200 15
```

On such a route `ReadTimeout` and `WriteTimeout` limit each read and write,
where other routes have them for the whole request and response, and
`Client.Timeout` likewise limits each `Read` of a `StreamResponse`. The server's
reader is good until the handler returns. What keeps its reader, as
`gzip.NewReader` does, takes `body.Share()`.

A `tls.Conn` that ends without the peer's goodbye gives `Err`, not a quiet end:
somebody may have cut it.

`os.File`, `net.Conn` and the response writer are `io.Writer`s, and the first two
are `io.Reader`s; `bufio.NewReaderFrom`, `NewScannerFrom` and `NewWriterTo`
buffer any of them.

## Tests

Tests are functions `func TestX(t testing.T)` in files ending `_test.alloy`, and
`alloyc test` runs them. `t` has `Error`, `Errorf`, `Fatal`, `Fatalf`, `Log`,
`Logf`, `Fail`, `FailNow`, `Failed`, `Skip` and `Skipf`. Each test runs in its
own process, and as many at once as there are CPUs.

A test with many cases gives each a name with `t.Run`, and `parallel` runs them at
the same time:

```go
package main

import (
	"fmt"
	"strconv"
	"testing"
)

func main() { fmt.Println(square(3)) }

func square(n int) int { return n * n }

// In a file of its own, square_test.alloy:

func TestSquare(t testing.T) {
	parallel([][2]int{{2, 4}, {3, 9}}, func(c) {
		t.Run(strconv.Itoa(c[0]), func(t) {
			if got := square(c[0]); got != c[1] {
				t.Errorf("got %d, want %d", got, c[1])
			}
		})
	})
}
```

Two tests that write the same file or listen on the same port get in each
other's way, so `alloyc test` fails and names them, even if it went well this
time. A test that writes files puts them in `t.TempDir()`, which is removed
after it, and one that listens asks for port 0, which is any free one. Where
there is only one of something, the tests that use it say so with
`t.Lock("database")`, and run one after another. A test that measures time asks
for the whole machine with `t.Alone()`.

Tests are built without optimisation, which is quicker. For tests that compute a
lot, `alloyc test -O2` may be. With thousands of small tests, `alloyc test -group`
saves time by running many of them in one process.

```sh
alloyc test                    # the tests of this directory
alloyc test -run Square -v     # those with Square in their name, with all they print
alloyc test ./...              # those of every directory below, too
alloyc test -orders 100        # each in 100 orders of its tasks
```

Tasks can't race for memory, but a program can still go wrong if they run in an
unlucky order. `-orders` tries many, and prints how to see a failure again.

`func BenchX(b mut testing.B)` does its work `b.N` times and is timed by
`alloyc test -bench .`.

## Packages from other repositories

`alloy.mod`, `alloy.sum` and `alloyc get` work much as Go's do. A library is a
git repository with an `alloy.mod` at its top and version tags:

```text
module github.com/bob/tables

alloy 0.1
```

```sh
git tag v1.0.0 && git push origin v1.0.0
```

A program that uses it has its own `alloy.mod`:

```sh
alloyc mod init github.com/ann/report
alloyc get github.com/bob/tables@v1.0.0
```

and imports it by its path, `import "github.com/bob/tables"`. To work on both at
once, add a line to the program's `alloy.mod`:

```text
replace github.com/bob/tables => ../tables
```

A dependency can't use the system unless you allow it. If `tables` reads files, the
build is refused until `alloy.mod` says that it may:

```text
allow github.com/bob/tables files
```

The error and `alloyc get` show which function needs it, and the line to add. The
services are `files`, `net`, `exec`, `env`, `clock`, `random`, `stdio` and
`process`. This is checked by the compiler and is no sandbox: a module that may
use `files` or `exec` can do nearly everything.

The differences from Go: there is no proxy or checksum database, so `alloy.sum`
records what you first downloaded; only `get`, `mod download` and `mod tidy` use
the network; and there is no `vendor` directory or workspace file.
[PACKAGES.md](PACKAGES.md) has the rules.

## Tools

`alloyc fmt -w` formats source, `alloyc check` only reports errors, `alloyc doc`
prints the comments of a package (`alloyc doc container/heap`) and, for one of
your own, what each function's result borrows, and
`alloyc lsp` serves editors. `alloyc build -g` keeps debug information for
`gdb` and `lldb`. `alloyc help` lists everything.

`alloyc check` looks at every function of the package, tests aside, and of the
packages of your own that it imports, whether or not `main` needs them, so it
works for a library without a `main` too. `build` and `run` report type errors in
all of them, but errors about moves and borrows only in what the program needs. A
generic function, or one with a parameter of an interface type, is checked for
the types that these packages use it with, and not at all if there are none.

## Common compile errors

**Use of a moved value.**

```go
// error: use of moved value "a"
package main

import "fmt"

func main() {
	a := []int{1}
	b := a
	fmt.Println(a, b)
}
```

Write `b := a.clone()`.

**Keeping something borrowed.**

```go
// error: only borrows its string here
package main

type User struct {
	name string
}

func nameOf(u User) string {
	return u.name
}

func main() {
	_ = nameOf(User{name: "a"})
}
```

Write `return u.name.clone()`.

**Changing a parameter that only borrows.**

```go
// error: a parameter can't be assigned to
package main

type Counter struct {
	n int
}

func bump(c Counter) {
	c.n++
}

func main() {
	bump(Counter{})
}
```

Declare `c mut Counter`.

**Go habits.**

```go
// error: there is no nil
package main

func main() {
	var xs []int
	if xs == nil {
	}
}
```

Use `len(xs) == 0`, or `Option[T]` for a value that may be missing.

**A `Result` that is dropped.**

```go
// error: is not used, so an error would go unnoticed
package main

import "os"

func main() {
	os.Remove("x")
}
```

Add `?`, use `match`, or write `_ = os.Remove("x")`.

**A closure or task still holds the variable.**

```go
// error: while a running task has exclusive access to it
package main

import "fmt"

func main() {
	x := 0
	go func() {
		x++
	}()
	fmt.Println(x)
}
```

Wrap the `go` in `scope { }` so that the task is finished before `x` is read.

## JSON

`json.Encode` and `json.Decode[T]` are compiled for each type: no reflection.
Exported fields are written under their names or `json:"name,omitempty"` tags,
as in Go, and those of an embedded struct among them. An enum variant is `"Empty"`, `{"Circle":2}` or `{"Rect":[1,2]}`.

```go
package main

import (
	"fmt"
	"json"
)

type Shape enum {
	Empty
	Circle(float64)
}

type User struct {
	Name  string   `json:"name"`
	Admin bool     `json:"admin,omitempty"`
	Tags  []string `json:"tags"`
	Shape Shape
}

func main() {
	u := User{Name: "Ann", Tags: []string{"a"}, Shape: Shape.Circle(2.0)}
	text := json.Encode(u)
	fmt.Println(text)
	match json.Decode[User](text) {
		Ok(v) => fmt.Println(v.Name, v.Shape)
		Err(e) => fmt.Println(e)
	}
	fmt.Println(json.Decode[[]int]("[1,\n x]"))
	doc := json.Parse("{\"n\": [1, 2.5]}").unwrap()
	if Some(n) := doc.Get("n") {
		fmt.Println(n.String(), n.Len())
	}
}
```

```text
{"name":"Ann","tags":["a"],"Shape":{"Circle":2}}
Ann Circle(2)
Err(json: line 2, column 2: invalid character)
[1,2.5] 2
```

A type may give its own form with `MarshalJSON() string` and
`UnmarshalJSON(data string) Result[void]`. Nesting deeper than 256 is refused.

## Time and logging

`time` has Go's `Time`, `Duration` and layouts; `log` writes Go's log lines to
standard error.

```go
package main

import (
	"fmt"
	"log"
	"time"
)

func main() {
	t := time.Date(2024, time.March, 5, 14, 7, 0, 0, time.UTC)
	later := t.Add(36 * time.Hour).AddDate(0, 1, 0)
	fmt.Println(later.Format("Mon 2 Jan 2006 15:04"), later.Sub(t))
	p := time.Parse(time.RFC3339, "2024-03-05T14:07:00+01:00").unwrap()
	fmt.Println(p.UTC().Format(time.Kitchen), time.ParseDuration("1h30m").unwrap())

	// key, value pairs of any types; Debug is off until log.SetLevel
	log.Info("served", "path", "/index", "took", 3 * time.Millisecond)
}
```

```text
Sun 7 Apr 2024 02:07 780h0m0s
1:07PM 1h30m0s
```

`time.Local` is the zone of the machine. `time.NewTicker(d)` gives a channel
`t.C` to receive from until `t.Stop()`.

## Running programs

`exec.Run` captures a program's output and exit status; a `Cmd` sets input,
directory and environment, and `Start` streams. Waiting doesn't stop other
tasks, and a cancelled scope kills the program.

```go
package main

import (
	"bufio"
	"os/exec"
	"fmt"
)

func main() {
	out := exec.Run("sh", "-c", "echo hi; exit 3").unwrap()
	fmt.Printf("%q %d\n", out.Stdout, out.Code)

	cmd := exec.Command("sort")
	cmd.Stdin = "b\na\n"
	fmt.Print(cmd.Run().unwrap().Stdout)

	p := exec.Command("cat").Start().unwrap()
	_ = p.Stdin.WriteString("streamed\n")
	_ = p.Stdin.Close()
	sc := bufio.NewScanner(p.Stdout)
	for sc.Scan() {
		fmt.Println("read", sc.Text())
	}
	fmt.Println(p.Wait())
	fmt.Println(exec.Run("no-such-program"))
}
```

```text
"hi\n" 3
a
b
read streamed
Ok(0)
Err(exec: "no-such-program": executable file not found in $PATH)
```

## Files, paths and signals

`os` has `Walk`, `CopyFile`, `RemoveAll`, `CreateTemp`, `MkdirTemp`, `Chmod`,
`Stat` with a `FileMode`, `Getwd`, `UserHomeDir` and `Hostname`; `path` has
`Match`, `Glob`, `Rel` and `Abs`. `signal.Notify` returns a channel.

```go
package main

import (
	"fmt"
	"os"
	"os/signal"
	"path"
	"time"
)

func main() {
	dir := os.MkdirTemp("", "tour-*").unwrap()
	defer os.RemoveAll(dir)
	os.MkdirAll(path.Join(dir, "src")).unwrap()
	os.WriteTextFile(path.Join(dir, "src/a.txt"), "a").unwrap()
	n := len(dir)
	os.Walk(dir, func(p string, info os.FileInfo) os.WalkAction {
		fmt.Println("." + p[n:], info.IsDir)
		return os.WalkAction.Continue
	}).unwrap()
	fmt.Println(len(path.Glob(dir + "/*/*.txt").unwrap()), path.Match("*.go", "x.go"))

	stop := signal.Notify(os.Interrupt, os.SIGTERM)
	select {
	case <-stop:
		fmt.Println("interrupted")
	case <-time.After(time.Millisecond):
		fmt.Println("finished")
	}
}
```

```text
. true
./src true
./src/a.txt false
1 Ok(true)
finished
```

## Regular expressions

`regexp` has Go's syntax and leftmost-first rules, in linear time. `Find`
functions return an `Option`. `\p` classes are not supported.

```go
package main

import (
	"fmt"
	"regexp"
)

func main() {
	re := regexp.MustCompile(`(?P<user>\w+)@(\w+)\.com`)
	line := "bob@example.com, amy@test.com"
	fmt.Println(re.MatchString(line), re.FindString(line))
	if Some(m) := re.FindStringSubmatch(line) {
		fmt.Println(m[re.SubexpIndex("user")], m[2])
	}
	fmt.Println(re.ReplaceAllString(line, "$2/${user}"))
	fmt.Println(regexp.MustCompile(`\s*,\s*`).Split(line, -1))
	fmt.Println(regexp.Compile("a("))
}
```

```text
true Some(bob@example.com)
bob example
example/bob, test/amy
[bob@example.com amy@test.com]
Err(error parsing regexp: missing closing ): `a(`)
```

## Digests and encodings

`crypto/sha256`, `crypto/sha512`, `crypto/sha1`, `crypto/md5`, `crypto/hmac`,
`crypto/pbkdf2`, `hash/crc32`, `encoding/hex` and `encoding/base64` have Go's
names. The one difference: `hmac.New` and `pbkdf2.Key` take a new hash
(`sha256.New()`), not the function that makes one. Compare tags with
`hmac.Equal`.

```go
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash/crc32"
)

func main() {
	data := []byte("hello")
	sum := sha256.Sum256(data)
	fmt.Println(hex.EncodeToString(sum[:])[:16])
	fmt.Println(base64.StdEncoding.EncodeToString(data), crc32.ChecksumIEEE(data))
}
```

```text
2cf24dba5fb0a30e
aGVsbG8= 907060870
```

## Encryption

`crypto/aead` encrypts and authenticates with AES-256-GCM, through the system's
OpenSSL 3. There is one key type and two calls: `Seal` picks a random nonce and
puts it in front of the result, and `Open` gives an `Err` if anything was
changed. Don't seal more than 2^32 messages with one key.

```go
package main

import (
	"crypto/aead"
	"fmt"
)

func main() {
	key := aead.NewKey()
	sealed := key.Seal([]byte("hello"), []byte("to Ann")).unwrap()
	fmt.Println(len(sealed), string(key.Open(sealed, []byte("to Ann")).unwrap()))
	fmt.Println(key.Open(sealed, []byte("to Bob")).is_err())
}
```

```text
33 hello
true
```

## Compression

`compress/gzip`, `compress/zlib` and `compress/flate` have Go's level
constants (in `flate`). `Compress` and `Decompress` work on data in memory;
`Decompress` needs the largest size you will accept, because a few bytes can
stand for gigabytes. `NewWriter` and `NewReader` work in pieces over any
`io.Writer` and `io.Reader`, which they keep. Call `Close` on a `Writer`: it is
not closed when dropped.

```go
package main

import (
	"compress/flate"
	"compress/gzip"
	"fmt"
	"strings"
)

func main() {
	text := []byte(strings.Repeat("so it goes. ", 100))
	small := gzip.Compress(text, flate.DefaultCompression).unwrap()
	back := gzip.Decompress(small, 1 << 20).unwrap()
	fmt.Println(len(text), len(small) < 100, len(back))
	fmt.Println(gzip.Decompress(small, 100))
}
```

```text
1200 true 1200
Err(flate: the output is larger than the limit of 100 bytes)
```

## Containers, tables and CSV

`slices`, `maps`, `bytes`, `container/heap` (a priority queue),
`container/deque`, `container/set`, `container/list`, `text/tabwriter` and
`encoding/csv` are generic where Go's use interfaces.

```go
package main

import (
	"container/heap"
	"encoding/csv"
	"fmt"
	"maps"
	"os"
	"slices"
	"text/tabwriter"
)

func main() {
	stock := map[string]int{"pear": 4, "apple": 7}
	w := tabwriter.NewWriter(os.Stdout, 0, 8, 1, ' ', 0)
	for _, name := range slices.Sorted(maps.Keys(stock)) {
		fmt.Fprintf(w, "%s\t%d\n", name, stock[name].or(0))
	}
	w.Flush().unwrap()

	q := heap.Ordered[int]()
	q.Push(3)
	q.Push(1)
	fmt.Println(q.Pop(), q.Len())

	r := csv.NewReader("a,\"b,c\"\n1,2\n")
	fmt.Println(r.ReadAll())
}
```

```text
apple 7
pear  4
Some(1) 1
Ok([[a b,c] [1 2]])
```

## Not there yet

- No `recover`.
