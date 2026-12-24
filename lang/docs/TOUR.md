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
| sum types by interface | `enum` and `match` |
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
  it, or to store it somewhere else, write `.clone()`.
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

A struct, list or map cannot hold a borrow. Keep an owned copy, or an index
into a list.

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

A `match` must cover every case. Arms are on separate lines. `switch` works as
in Go, without `fallthrough`.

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
}
```

```text
49
285
5 [0 1 2 3 4]
[1 4 9]
```

## Command-line programs

`args` replaces Go's `flag`. Other packages: `fmt strings strconv os bufio path
unicode math rand time sort errors sync testing`.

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

## Tests

Tests are functions `func TestX(t mut testing.T)` in files ending
`_test.alloy`. `alloyc test` runs them, `alloyc test ./...` runs those of every
directory below. `t` has `Error`, `Errorf`, `Fatal`, `Fatalf`, `Log`, `Logf`,
`Fail` and `Failed`. Each test runs in its own process.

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
as in Go. An enum variant is `"Empty"`, `{"Circle":2}` or `{"Rect":[1,2]}`.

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

`crypto/sha256`, `crypto/sha1`, `crypto/md5`, `hash/crc32`, `encoding/hex` and
`encoding/base64` have Go's names.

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

- Interface values work (lists, fields, results), but there is no type switch on
  them; use an `enum` with `match` when you need to know which type it is.
- No struct embedding, struct patterns, local types, type aliases or `recover`.
- A closure cannot call itself. Write a named function.
- No networking.
- `_ = xs[i]` does not check the index.
