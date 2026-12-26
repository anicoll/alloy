package tests

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// compressTool does the jobs listed in a file, one a line:
//
//	c format level chunk in out    compress
//	d format chunk in out          decompress
//
// With chunk 0 it uses the one-call function, else the Writer or Reader with
// pieces of at most chunk bytes.
const compressTool = `package main

import (
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"os"
	"rand"
	"strconv"
	"strings"
)

// Pieces gives a file a few bytes at a time.
type Pieces struct {
	data []byte
	at   int
	most int
	r    rand.Rand
}

func (p mut Pieces) Read(buf mut []byte) Result[int] {
	n := min(len(buf), len(p.data) - p.at, 1 + p.r.Intn(p.most))
	for i := range n {
		buf[i] = p.data[p.at + i]
	}
	p.at += n
	return Ok(n)
}

type Sink interface {
	mut Write(data []byte) Result[int]
	mut Flush() Result[void]
	mut Close() Result[void]
}

func feed(w mut Sink, data []byte, chunk int) Result[void] {
	r := rand.New(1)
	at := 0
	for at < len(data) {
		n := min(len(data) - at, r.Intn(chunk + 1))
		_ = w.Write(data[at:at + n])?
		at += n
		if r.Intn(20) == 0 {
			w.Flush()?
		}
	}
	w.Close()?
	return w.Close()
}

type Source interface {
	mut Read(buf mut []byte) Result[int]
}

func drain(z mut Source, chunk int) Result[[]byte] {
	r := rand.New(2)
	out := []byte{}
	buf := make([]byte, chunk)
	for {
		n := z.Read(buf[:1 + r.Intn(chunk)])?
		if n == 0 {
			return Ok(out)
		}
		out.extend(buf[:n])
	}
}

func compress(format string, level int, chunk int, data []byte, out string) Result[void] {
	if chunk == 0 {
		c := match format {
			"flate" => flate.Compress(data, level)?
			"gzip" => gzip.Compress(data, level)?
			_ => zlib.Compress(data, level)?
		}
		return os.WriteFile(out, c)
	}
	f := os.Create(out)?
	if format == "flate" {
		w := flate.NewWriter(f, level)?
		return feed(w, data, chunk)
	}
	if format == "gzip" {
		w := gzip.NewWriter(f, level)?
		return feed(w, data, chunk)
	}
	w := zlib.NewWriter(f, level)?
	return feed(w, data, chunk)
}

func decompress(format string, chunk int, data own []byte) Result[[]byte] {
	if chunk == 0 {
		return match format {
			"flate" => flate.Decompress(data, 1 << 24)
			"gzip" => gzip.Decompress(data, 1 << 24)
			_ => zlib.Decompress(data, 1 << 24)
		}
	}
	src := Pieces{data: data, at: 0, most: chunk, r: rand.New(3)}
	if format == "flate" {
		z := flate.NewReader(src)
		return drain(z, chunk)
	}
	if format == "gzip" {
		z := gzip.NewReader(src)?
		return drain(z, chunk)
	}
	z := zlib.NewReader(src)?
	return drain(z, chunk)
}

func main() Result[void] {
	for _, line := range strings.Split(os.ReadTextFile(os.Args[1])?, "\n") {
		f := strings.Fields(line)
		if len(f) == 5 {
			chunk := strconv.Atoi(f[2])?
			data := os.ReadFile(f[3])?
			match decompress(f[1], chunk, data) {
				Ok(d) => os.WriteFile(f[4], d)?
				Err(e) => fmt.Println(line, e)
			}
		} else if len(f) == 6 {
			level := strconv.Atoi(f[2])?
			chunk := strconv.Atoi(f[3])?
			data := os.ReadFile(f[4])?
			compress(f[1], level, chunk, data, f[5])?
		}
	}
	return Ok()
}
`

// compressInputs are data of many shapes and of sizes around the limits of
// windows, blocks and buffers.
func compressInputs() map[string][]byte {
	r := rand.New(rand.NewSource(7))
	random := func(n int) []byte {
		b := make([]byte, n)
		r.Read(b)
		return b
	}
	words := strings.Fields("the of and a to in is you that it he was for on are as with his they at be this have from or one had by word but not what all were we when your can said there use an each which she do how their if")
	text := func(n int) []byte {
		var b bytes.Buffer
		for b.Len() < n {
			b.WriteString(words[r.Intn(len(words))])
			b.WriteByte(" \n."[r.Intn(3)])
		}
		return b.Bytes()[:n]
	}
	in := map[string][]byte{
		"empty":  {},
		"one":    {'x'},
		"short":  []byte("abcabcabcabc"),
		"zeros":  make([]byte, 1<<20),
		"random": random(200000),
		"text":   text(300000),
	}
	for _, n := range []int{2, 3, 4, 5, 257, 258, 259, 16383, 16384, 16385, 32767, 32768, 32769, 65535, 65536, 65537, 98304, 131071, 131072, 131073, 163840} {
		in[fmt.Sprintf("text%d", n)] = text(n)
		in[fmt.Sprintf("random%d", n)] = random(n)
	}
	for period := 1; period <= 9; period++ {
		in[fmt.Sprintf("period%d", period)] = bytes.Repeat(random(period), 70000/period)
	}
	// Repeats at the edge of the window.
	for _, gap := range []int{32767, 32768, 32769} {
		b := append(random(300), make([]byte, gap-300)...)
		in[fmt.Sprintf("far%d", gap)] = append(b, b[:300]...)
	}
	// Counts that would make code words longer than 15 bits.
	var skew []byte
	for s, a, b := 0, 1, 1; s < 24; s, a, b = s+1, b, a+b {
		skew = append(skew, bytes.Repeat([]byte{byte(s)}, a)...)
	}
	r.Shuffle(len(skew), func(i, j int) { skew[i], skew[j] = skew[j], skew[i] })
	in["skewed"] = skew
	mixed := append(text(50000), random(70000)...)
	mixed = append(mixed, make([]byte, 40000)...)
	in["mixed"] = append(mixed, text(50000)...)
	return in
}

func goCompress(t *testing.T, format string, level int, data []byte, flushEvery int) []byte {
	t.Helper()
	var out bytes.Buffer
	var w interface {
		io.WriteCloser
		Flush() error
	}
	var err error
	switch format {
	case "flate":
		w, err = flate.NewWriter(&out, level)
	case "gzip":
		g, e := gzip.NewWriterLevel(&out, level)
		if e == nil {
			g.Name, g.Comment, g.Extra, g.ModTime = "name é", "comment", []byte{1, 2, 3}, time.Unix(1700000000, 0)
		}
		w, err = g, e
	default:
		w, err = zlib.NewWriterLevel(&out, level)
	}
	if err != nil {
		t.Fatal(err)
	}
	for flushEvery > 0 && len(data) > flushEvery {
		w.Write(data[:flushEvery])
		w.Flush()
		data = data[flushEvery:]
	}
	w.Write(data)
	w.Close()
	return out.Bytes()
}

func goDecompress(format string, data []byte) ([]byte, error) {
	var r io.Reader
	var err error
	switch format {
	case "flate":
		r = flate.NewReader(bytes.NewReader(data))
	case "gzip":
		r, err = gzip.NewReader(bytes.NewReader(data))
	default:
		r, err = zlib.NewReader(bytes.NewReader(data))
	}
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

// Go reads what Alloy writes, and Alloy what Go writes.
func TestCompressAgainstGo(t *testing.T) {
	bin := buildAlloy(t, compressTool)
	dir := t.TempDir()
	formats := []string{"flate", "gzip", "zlib"}
	type check struct {
		what, file, format string
		want               []byte
		compressed         bool
	}
	var checks []check
	var jobs strings.Builder
	n := 0
	for name, data := range compressInputs() {
		in := filepath.Join(dir, name)
		if err := os.WriteFile(in, data, 0o600); err != nil {
			t.Fatal(err)
		}
		for i := 0; i <= 10; i++ {
			level := i - 1
			format := formats[(i+len(data))%3]
			chunk := 0
			if i%2 == 1 {
				chunk = []int{100000, 3000, 7}[(i/2)%3]
				if chunk < 100 && len(data) > 70000 {
					chunk = 200000
				}
			}
			out := filepath.Join(dir, fmt.Sprintf("c%d", n))
			n++
			fmt.Fprintf(&jobs, "c %s %d %d %s %s\n", format, level, chunk, in, out)
			checks = append(checks, check{fmt.Sprintf("compress %s %s level %d chunk %d", name, format, level, chunk), out, format, data, true})
		}
		for i, level := range []int{flate.HuffmanOnly, 0, 1, 6, 9, 5} {
			format := formats[(i+len(data))%3]
			flushEvery := 0
			if i == 5 {
				flushEvery = 1000
			}
			packed := goCompress(t, format, level, data, flushEvery)
			if format == "gzip" && i%2 == 1 {
				packed = append(packed, goCompress(t, format, 1, data, 0)...)
			}
			want := data
			if format == "gzip" && i%2 == 1 {
				want = append(append([]byte{}, data...), data...)
			}
			file := filepath.Join(dir, fmt.Sprintf("g%d", n))
			if err := os.WriteFile(file, packed, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, chunk := range []int{0, []int{50000, 3, 1000}[i%3]} {
				if chunk > 0 && chunk < 100 && len(packed) > 70000 {
					chunk = 40000
				}
				out := filepath.Join(dir, fmt.Sprintf("d%d", n))
				n++
				fmt.Fprintf(&jobs, "d %s %d %s %s\n", format, chunk, file, out)
				checks = append(checks, check{fmt.Sprintf("decompress %s %s level %d chunk %d", name, format, level, chunk), out, format, want, false})
			}
		}
	}
	list := filepath.Join(dir, "jobs")
	if err := os.WriteFile(list, []byte(jobs.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, list).CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("%v\n%.3000s", err, out)
	}
	for _, c := range checks {
		got, err := os.ReadFile(c.file)
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		if c.compressed {
			if got, err = goDecompress(c.format, got); err != nil {
				t.Errorf("%s: Go: %v", c.what, err)
				continue
			}
		}
		if !bytes.Equal(got, c.want) {
			t.Errorf("%s: %d bytes, want %d, or different ones", c.what, len(got), len(c.want))
		}
	}
}

// damageTool cuts short, flips bits in and overwrites compressed data, and
// decompresses the result both ways, which must agree. Its arguments are a
// format, a file of compressed data, what that holds, and how many times to
// damage it.
const damageTool = `package main

import (
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"os"
	"rand"
	"slices"
	"strconv"
	"strings"
)

type Bytes struct {
	data []byte
	at   int
	r    rand.Rand
}

func (b mut Bytes) Read(buf mut []byte) Result[int] {
	n := min(len(buf), len(b.data) - b.at, 1 + b.r.Intn(2000))
	for i := range n {
		buf[i] = b.data[b.at + i]
	}
	b.at += n
	return Ok(n)
}

type Source interface {
	mut Read(buf mut []byte) Result[int]
}

const limit = 400000

func drain(z mut Source, size int) Result[[]byte] {
	out := []byte{}
	buf := make([]byte, size)
	for {
		n := z.Read(buf)?
		if n == 0 {
			return Ok(out)
		}
		out.extend(buf[:n])
		if len(out) > limit {
			return Err(errorf("too much"))
		}
	}
}

func once(format string, data []byte) Result[[]byte] {
	return match format {
		"flate" => flate.Decompress(data, limit)
		"gzip" => gzip.Decompress(data, limit)
		_ => zlib.Decompress(data, limit)
	}
}

func stream(format string, data []byte, r mut rand.Rand) Result[[]byte] {
	src := Bytes{data: data.clone(), at: 0, r: rand.New(uint(r.Intn(1 << 30)))}
	size := 1 + r.Intn(70000)
	if format == "flate" {
		z := flate.NewReader(src)
		return drain(z, size)
	}
	if format == "gzip" {
		z := gzip.NewReader(src)?
		return drain(z, size)
	}
	z := zlib.NewReader(src)?
	return drain(z, size)
}

func main() Result[void] {
	format := os.Args[1]
	packed := os.ReadFile(os.Args[2])?
	want := os.ReadFile(os.Args[3])?
	times := strconv.Atoi(os.Args[4])?
	r := rand.New(uint(times))
	good := 0
	for i := range times {
		data := packed.clone()
		cut := false
		match i % 4 {
			0 => {
				n := r.Intn(len(data))
				if len(data) <= times / 4 {
					n = i / 4 % len(data)
				}
				data.truncate(n)
				cut = true
			}
			1 => {
				for _ := range 1 + r.Intn(4) {
					at := r.Intn(len(data))
					if r.Intn(2) == 0 {
						// The headers and code descriptions are at the front.
						at = r.Intn(min(len(data), 100))
					}
					data[at] ^= byte(1 << r.Intn(8))
				}
			}
			2 => {
				at := r.Intn(len(data))
				for k := at; k < min(len(data), at + 1 + r.Intn(40)); k++ {
					data[k] = byte(r.Intn(256))
				}
			}
			_ => {
				// Junk after a good start.
				data.truncate(r.Intn(min(len(data), 30)))
				for _ := range r.Intn(2000) {
					data.append(byte(r.Intn(256)))
				}
			}
		}
		a := once(format, data)
		b := stream(format, data, r)
		match a {
			Ok(x) => {
				good++
				if cut && format != "gzip" {
					return Err(errorf("case %d: cut short, yet Ok", i))
				}
				if format != "flate" && i % 4 != 3 && !slices.Equal(x, want) {
					return Err(errorf("case %d: wrong data passed the checksum", i))
				}
				match b {
					Ok(y) => if !slices.Equal(x, y) {
						return Err(errorf("case %d: the Reader gives other data", i))
					}
					Err(e) => return Err(errorf("case %d: only the Reader fails: %v", i, e))
				}
			}
			// The Reader doesn't look at what follows the stream.
			Err(e) => if b.is_ok() && !(format != "gzip" && strings.Contains(e.message(), "after the end")) {
				return Err(errorf("case %d: only Decompress fails: %v", i, e))
			}
		}
	}
	fmt.Println("done", times, good < times)
	return Ok()
}
`

// Damaged input gives Err: no panic, hang or bad access.
func TestCompressDamaged(t *testing.T) {
	bin := buildAlloy(t, damageTool, "--sanitize", "-O1")
	inputs := compressInputs()
	dir := t.TempDir()
	for _, c := range []struct {
		name, format string
		level, times int
	}{
		{"short", "flate", 6, 600}, {"short", "gzip", 6, 600}, {"short", "zlib", 6, 600},
		{"text5", "flate", 0, 400}, {"text16385", "flate", 6, 1500}, {"text16385", "gzip", 9, 1500},
		{"text16385", "zlib", 1, 1500}, {"mixed", "flate", 6, 600}, {"mixed", "gzip", 1, 600},
		{"period3", "zlib", 6, 600}, {"random16385", "flate", 6, 400}, {"skewed", "flate", -2, 400},
		{"far32768", "gzip", 9, 600},
	} {
		data := inputs[c.name]
		packed := goCompress(t, c.format, c.level, data, 7000)
		file, want := filepath.Join(dir, "packed"), filepath.Join(dir, "want")
		os.WriteFile(file, packed, 0o600)
		os.WriteFile(want, data, 0o600)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		out, err := exec.CommandContext(ctx, bin, c.format, file, want, fmt.Sprint(c.times)).CombinedOutput()
		cancel()
		if err != nil || string(out) != fmt.Sprintf("done %d true\n", c.times) {
			t.Errorf("%s %s: %v\n%.3000s", c.name, c.format, err, out)
		}
	}
}

// What has been flushed can be read before anything more arrives.
func TestCompressReadsFlushedData(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"compress/gzip"
	"os"
)

func main() Result[void] {
	z := gzip.NewReader(os.Stdin)?
	buf := make([]byte, 100)
	for {
		n := z.Read(buf)?
		if n == 0 {
			return Ok()
		}
		_ = os.Stderr.WriteString(string(buf[:n].clone()) + "\n")?
	}
}
`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StderrPipe() // stdout is buffered
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w := gzip.NewWriter(in)
	lines := bufio.NewReader(out)
	for _, word := range []string{"first", "second", "third"} {
		io.WriteString(w, word)
		w.Flush()
		got, err := lines.ReadString('\n')
		if err != nil || got != word+"\n" {
			t.Fatalf("after flushing %q: %q, %v", word, got, err)
		}
	}
	w.Close()
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
