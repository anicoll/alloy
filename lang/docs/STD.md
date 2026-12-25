# Standard library

Generated from the comments in `std/` by `UPDATE=1 go test ./doc`; don't edit.
The same text is printed by `alloyc doc <package>[.<symbol>]`.

- [args](#package-args)
- [bufio](#package-bufio)
- [bytes](#package-bytes)
- [container/deque](#package-containerdeque)
- [container/heap](#package-containerheap)
- [container/list](#package-containerlist)
- [container/set](#package-containerset)
- [crypto/md5](#package-cryptomd5)
- [crypto/sha1](#package-cryptosha1)
- [crypto/sha256](#package-cryptosha256)
- [crypto/tls](#package-cryptotls)
- [encoding/base64](#package-encodingbase64)
- [encoding/csv](#package-encodingcsv)
- [encoding/hex](#package-encodinghex)
- [errors](#package-errors)
- [fmt](#package-fmt)
- [hash/crc32](#package-hashcrc32)
- [http](#package-http)
- [io](#package-io)
- [json](#package-json)
- [log](#package-log)
- [maps](#package-maps)
- [math](#package-math)
- [net](#package-net)
- [os](#package-os)
- [os/exec](#package-osexec)
- [os/signal](#package-ossignal)
- [path](#package-path)
- [prelude](#package-prelude)
- [rand](#package-rand)
- [regexp](#package-regexp)
- [slices](#package-slices)
- [sort](#package-sort)
- [strconv](#package-strconv)
- [strings](#package-strings)
- [sync](#package-sync)
- [testing](#package-testing)
- [text/tabwriter](#package-texttabwriter)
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
func (c CommandLine) StringsValue(name string) &[]string
```

StringsValue is every value the flag called name was given, in order. It
panics if no flag has that name.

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
func (p mut Parser) Strings(name string, help string)
```

Strings declares a flag that takes text and may be given several times.

```
func (p mut Parser) Usage(positional string)
```

Usage describes the positional arguments in the help text.

## package bufio

Package bufio: buffered reading and writing of files, sockets and anything
else that is an io.Reader or io.Writer.

```
func NewReader(f os.File) Reader
```

NewReader returns a Reader that reads from f. The caller's f stays open and
usable.

```
func NewReaderFrom(f own io.Reader) Reader
```

NewReaderFrom reads lines from any reader, which it keeps.

```
func NewScanner(f os.File) Scanner
```

NewScanner returns a Scanner that reads lines from f. The caller's f stays
open and usable.

```
func NewScannerFrom(f own io.Reader) Scanner
```

NewScannerFrom scans any reader, which it keeps.

```
func NewWriter(f os.File) Writer
```

NewWriter returns a buffered Writer on f. The caller's f stays open and
usable.

```
func NewWriterTo(f own io.Writer) Writer
```

NewWriterTo buffers writes to any writer, which it keeps.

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

## package bytes

Package bytes is package strings for []byte. Functions that only cut return a
borrowed window; ones that build make new lists.

```
func Compare(a []byte, b []byte) int
```

Compare is -1, 0 or 1 as a sorts before, the same as, or after b.

```
func Contains(b []byte, sub []byte) bool
```

Contains reports whether sub is in b.

```
func ContainsAny(b []byte, chars string) bool
```

ContainsAny reports whether any of the characters in chars is in b.

```
func Count(b []byte, sep []byte) int
```

Count is how often sep occurs in b without overlapping; for an empty sep,
one more than the number of UTF-8 characters.

```
func Equal(a []byte, b []byte) bool
```

Equal reports whether a and b have the same bytes.

```
func EqualFold(a []byte, b []byte) bool
```

EqualFold reports whether a and b are equal when case is ignored.

```
func Fields(b []byte) [][]byte
```

Fields splits b around runs of white space. The pieces are new lists.

```
func HasPrefix(b []byte, prefix []byte) bool
```

HasPrefix reports whether b starts with prefix.

```
func HasSuffix(b []byte, suffix []byte) bool
```

HasSuffix reports whether b ends with suffix.

```
func Index(b []byte, sep []byte) int
```

Index is where sep first starts in b, or -1.

```
func IndexByte(b []byte, c byte) int
```

IndexByte is where c first is in b, or -1.

```
func Join(parts [][]byte, sep []byte) []byte
```

Join makes a new list of the parts with sep between them.

```
func LastIndex(b []byte, sep []byte) int
```

LastIndex is where sep last starts in b, or -1.

```
func NewBuffer(data own []byte) Buffer
```

NewBuffer is a Buffer that takes over data and reads from its start.

```
func NewBufferString(s string) Buffer
```

NewBufferString is a Buffer holding a copy of s.

```
func Repeat(b []byte, count int) []byte
```

Repeat is a new list of b count times over. A negative count panics.

```
func Replace(b []byte, old []byte, new []byte, n int) []byte
```

Replace is a new list with the first n occurrences of old replaced by new;
all of them if n < 0.

```
func ReplaceAll(b []byte, old []byte, new []byte) []byte
```

ReplaceAll is a new list with every occurrence of old replaced by new.

```
func Split(b []byte, sep []byte) [][]byte
```

Split cuts b at every sep. The pieces are new lists, not windows of b.

```
func SplitN(b []byte, sep []byte, n int) [][]byte
```

SplitN is Split into at most n pieces, the last with the rest; all of them
if n < 0, none if n is 0. The pieces are new lists.

```
func ToLower(b []byte) []byte
```

ToLower is a new list with the letters in lower case.

```
func ToUpper(b []byte) []byte
```

ToUpper is a new list with the letters in upper case.

```
func Trim(b []byte, cutset string) &[]byte
```

Trim is b without the characters of cutset at either end, borrowed from b.

```
func TrimLeft(b []byte, cutset string) &[]byte
```

TrimLeft is b without leading characters of cutset, borrowed from b.

```
func TrimPrefix(b []byte, prefix []byte) &[]byte
```

TrimPrefix is b without the prefix, or all of b if it does not start with
it, borrowed from b.

```
func TrimRight(b []byte, cutset string) &[]byte
```

TrimRight is b without trailing characters of cutset, borrowed from b.

```
func TrimSpace(b []byte) &[]byte
```

TrimSpace is b without leading and trailing white space, borrowed from b.

```
func TrimSuffix(b []byte, suffix []byte) &[]byte
```

TrimSuffix is b without the suffix, or all of b if it does not end with it,
borrowed from b.

```
type Buffer struct { /* unexported fields */ }
```

A Buffer grows as it is written to and is read from the front.

```
func (b Buffer) Bytes() &[]byte
```

Bytes is the unread part.

```
func (b Buffer) Len() int
```

Len is the number of unread bytes.

```
func (b mut Buffer) Read(p mut []byte) int
```

Read moves bytes into p and returns how many; 0 when nothing is left.

```
func (b mut Buffer) ReadString(delim byte) Option[string]
```

ReadString reads up to and including delim; the rest of the buffer if there
is none, and None when the buffer is empty.

```
func (b mut Buffer) Reset()
```

Reset empties the buffer.

```
func (b Buffer) String() string
```

String is a copy of the unread part.

```
func (b mut Buffer) Write(p []byte) Result[int]
```

Write appends p. It never returns Err.

```
func (b mut Buffer) WriteByte(c byte)
```

WriteByte appends c.

```
func (b mut Buffer) WriteRune(r rune)
```

WriteRune appends r as UTF-8.

```
func (b mut Buffer) WriteString(s string) Result[int]
```

WriteString appends s. It never returns Err.

## package container/deque

Package deque is a queue open at both ends, kept in a ring.

```
func New[T any]() Deque[T]
```

New is an empty Deque.

```
type Deque[T any] struct { /* unexported fields */ }
```

Deque takes and gives values at both ends in constant time (amortised).

```
func (d Deque[T]) At(i int) Option[&T]
```

At borrows the i-th element from the front, or is None if there is none.

```
func (d Deque[T]) Back() Option[&T]
```

Back borrows the back element, or is None when empty.

```
func (d Deque[T]) Front() Option[&T]
```

Front borrows the front element, or is None when empty.

```
func (d Deque[T]) Len() int
```

Len is the number of elements.

```
func (d mut Deque[T]) PopBack() Option[T]
```

PopBack takes the back element, or is None when empty.

```
func (d mut Deque[T]) PopFront() Option[T]
```

PopFront takes the front element, or is None when empty.

```
func (d mut Deque[T]) PushBack(v own T)
```

PushBack adds v at the back.

```
func (d mut Deque[T]) PushFront(v own T)
```

PushFront adds v at the front.

## package container/heap

Package heap is a priority queue: Pop returns the element that less puts
first.

	q := heap.New(func(a Job, b Job) bool { return a.due < b.due })
	small := heap.Ordered[int]()

```
func New[T any](less own func(T, T) bool) Heap[T]
```

New is an empty Heap ordered by less.

```
func Ordered[T ordered]() Heap[T]
```

Ordered is a heap whose smallest element comes first.

```
type Heap[T any] struct { /* unexported fields */ }
```

Heap is a priority queue, made by New or Ordered.

```
func (h Heap[T]) Len() int
```

Len is the number of elements.

```
func (h Heap[T]) Peek() Option[&T]
```

Peek borrows the element Pop would return, or is None when empty.

```
func (h mut Heap[T]) Pop() Option[T]
```

Pop takes the first element by less, or is None when empty.

```
func (h mut Heap[T]) Push(v own T)
```

Push adds v.

## package container/list

Package list is a doubly linked list. An element is named by a handle, which
stops working once the element is removed.

```
func New[T any]() List[T]
```

New is an empty List.

```
type Element struct { /* unexported fields */ }
```

Element is the handle of one element of a List. It means nothing to another
List.

```
type List[T any] struct { /* unexported fields */ }
```

Node 0 is the ring's head, so nothing needs a special case at the ends.

```
func (l List[T]) Back() Option[Element]
```

Back is the last element, or None when empty.

```
func (l List[T]) Front() Option[Element]
```

Front is the first element, or None when empty.

```
func (l mut List[T]) InsertAfter(v own T, mark Element) Element
```

InsertAfter adds v after mark. It panics if mark was removed.

```
func (l mut List[T]) InsertBefore(v own T, mark Element) Element
```

InsertBefore adds v before mark. It panics if mark was removed.

```
func (l List[T]) Len() int
```

Len is the number of elements.

```
func (l mut List[T]) MoveToBack(e Element)
```

MoveToBack moves e to the back; nothing if it was removed.

```
func (l mut List[T]) MoveToFront(e Element)
```

MoveToFront moves e to the front; nothing if it was removed.

```
func (l List[T]) Next(e Element) Option[Element]
```

Next is the element after e: None at the back or if e was removed.

```
func (l List[T]) Prev(e Element) Option[Element]
```

Prev is the element before e: None at the front or if e was removed.

```
func (l mut List[T]) PushBack(v own T) Element
```

PushBack adds v at the back and returns its handle.

```
func (l mut List[T]) PushFront(v own T) Element
```

PushFront adds v at the front and returns its handle.

```
func (l mut List[T]) Remove(e Element) Option[T]
```

Remove takes e out and returns its value, or None if it was removed before.

```
func (l List[T]) Value(e Element) Option[&T]
```

Value borrows what e holds, or is None if e was removed.

## package container/set

Package set is a set of comparable values, listed in the order added.

```
func New[T comparable]() Set[T]
```

New is an empty Set.

```
func Of[T comparable](items ...T) Set[T]
```

Of is a Set of clones of the items.

```
type Set[T comparable] struct { /* unexported fields */ }
```

Set is a set, made by New or Of.

```
func (s mut Set[T]) Add(v own T) bool
```

Add reports whether v was new.

```
func (s Set[T]) Difference(t Set[T]) Set[T]
```

Difference is a new set of the values of s that are not in t.

```
func (s Set[T]) Has(v T) bool
```

Has reports whether v is in the set.

```
func (s Set[T]) Intersect(t Set[T]) Set[T]
```

Intersect is a new set of the values of s that are in t.

```
func (s Set[T]) Items() []T
```

Items is a new list of clones of the values, in the order added.

```
func (s Set[T]) Len() int
```

Len is the number of values.

```
func (s mut Set[T]) Remove(v T) bool
```

Remove reports whether v was there.

```
func (s Set[T]) SubsetOf(t Set[T]) bool
```

SubsetOf reports whether every value of s is in t.

```
func (s Set[T]) Union(t Set[T]) Set[T]
```

Union is a new set of the values in either.

## package crypto/md5

Package md5 implements MD5. It is broken as a security measure.

```
const Size = 16
```

bytes in a digest

```
const BlockSize = 64
```

bytes hashed at a time

```
func New() Digest
```

New is a Digest with nothing written yet.

```
func Sum(data []byte) [16]byte
```

Sum is the digest of data.

```
type Digest struct { /* unexported fields */ }
```

A Digest is a MD5 computation in progress.

```
func (d Digest) Sum(b []byte) []byte
```

Sum appends the digest of what was written to b.

```
func (d mut Digest) Write(data []byte) Result[int]
```

Write adds data to what is hashed. It never returns Err.

```
func (d mut Digest) WriteString(s string) Result[int]
```

WriteString adds s to what is hashed. It never returns Err.

## package crypto/sha1

Package sha1 implements SHA-1. It is broken as a security measure.

```
const Size = 20
```

bytes in a digest

```
const BlockSize = 64
```

bytes hashed at a time

```
func New() Digest
```

New is a Digest with nothing written yet.

```
func Sum(data []byte) [20]byte
```

Sum is the digest of data.

```
type Digest struct { /* unexported fields */ }
```

A Digest is a SHA-1 computation in progress.

```
func (d Digest) Sum(b []byte) []byte
```

Sum appends the digest of what was written to b.

```
func (d mut Digest) Write(data []byte) Result[int]
```

Write adds data to what is hashed. It never returns Err.

```
func (d mut Digest) WriteString(s string) Result[int]
```

WriteString adds s to what is hashed. It never returns Err.

## package crypto/sha256

Package sha256 implements SHA-256.

```
const Size = 32
```

bytes in a digest

```
const BlockSize = 64
```

bytes hashed at a time

```
func New() Digest
```

New is a Digest with nothing written yet.

```
func Sum256(data []byte) [32]byte
```

Sum256 is the digest of data.

```
type Digest struct { /* unexported fields */ }
```

A Digest is a SHA-256 computation in progress.

```
func (d Digest) Sum(b []byte) []byte
```

Sum appends the digest of what was written to b.

```
func (d mut Digest) Write(data []byte) Result[int]
```

Write adds data to what is hashed. It never returns Err.

```
func (d mut Digest) WriteString(s string) Result[int]
```

WriteString adds s to what is hashed. It never returns Err.

## package crypto/tls

Package tls: encrypted connections, TLS 1.2 and 1.3. A client checks the
server's certificate against the system's roots and the server's name unless
told otherwise. As with net, a call that would block parks the task and can be
cancelled, and one task may read while another writes.

The work is done by the system's OpenSSL 3, which is loaded when a program
first uses this package. Without it, every function here returns an error that
says what to install.

```
const VersionTLS12 = 0x0303
```

VersionTLS12 is TLS 1.2, the oldest that this package speaks.

```
const (
	VersionTLS13 = 0x0304
)
```

VersionTLS13 is TLS 1.3.

```
func Client(raw own net.Conn, cfg Config) Result[Conn]
```

Client makes the client's end of an encrypted connection out of raw.
cfg.ServerName must be set, or InsecureSkipVerify. The handshake happens with
the first read or write, or in Handshake.

```
func Dial(network string, address string, cfg Config) Result[Conn]
```

Dial connects to "host:port" ("tcp") or a path ("unix") and does the
handshake. The certificate must be valid for the host, or cfg.ServerName.

```
func DialTimeout(network string, address string, cfg Config, d time.Duration) Result[Conn]
```

DialTimeout is Dial with a limit on all of it together.

```
func Listen(network string, address string, cfg Config) Result[Listener]
```

Listen accepts on "host:port" ("tcp"; ":0" picks a port) or a path ("unix").
cfg needs Certificates.

```
func LoadX509KeyPair(certFile string, keyFile string) Result[Certificate]
```

LoadX509KeyPair reads a certificate, followed by any intermediate ones, and
its private key from PEM files.

```
func NewCertPool() CertPool
```

NewCertPool is an empty pool, which trusts nobody.

```
func NewDialer(cfg Config) Result[Dialer]
```

NewDialer prepares a Config for connecting.

```
func NewListener(l own net.Listener, cfg Config) Result[Listener]
```

NewListener takes encrypted connections from l.

```
func Server(raw own net.Conn, cfg Config) Result[Conn]
```

Server makes the server's end of an encrypted connection out of raw. The
handshake happens with the first read or write, or in Handshake.

```
func SystemCertPool() CertPool
```

SystemCertPool has the system's roots, to add others to.

```
func VersionName(version int) string
```

VersionName gives "TLS 1.3" for VersionTLS13.

```
func X509KeyPair(certPEM []byte, keyPEM []byte) Result[Certificate]
```

X509KeyPair is LoadX509KeyPair for PEM data in memory.

```
type CertPool struct { /* unexported fields */ }
```

CertPool is a set of certificates to trust.

```
func (p mut CertPool) AppendCertsFromPEM(pem []byte) Result[void]
```

AppendCertsFromPEM adds the certificates in PEM data. Err if there are none or
one is malformed; the pool is then unchanged.

```
type Certificate struct { /* unexported fields */ }
```

Certificate is a certificate, those leading from it to a root, and its private
key. Copies made with clone share it.

```
type Config struct {
	RootCAs Option[CertPool]
	ServerName string
	Certificates []Certificate
	InsecureSkipVerify bool
	MinVersion int
	NextProtos []string
}
```

Config says how to make connections. Config{} is right for a client; a server
needs Certificates.

```
type Conn struct { /* unexported fields */ }
```

Conn is an encrypted connection. Its methods only borrow it, so one task may
read while another writes. An io.Reader and io.Writer. Dropping it tells the
other end that the data is complete, unless a write has failed; that waits at
most 5 seconds.

```
func (c mut Conn) Abort()
```

Abort closes the connection without telling the peer that the data is
complete, so that what it got counts as cut off.

```
func (c Conn) Alive() bool
```

Alive reports whether an idle connection can still be used: the peer has not
closed it, and there is nothing to read.

```
func (c mut Conn) Close()
```

Close closes the connection now rather than when c is dropped.

```
func (c Conn) CloseWrite() Result[void]
```

CloseWrite tells the peer no more is coming; reading still works.

```
func (c Conn) ConnectionState() ConnectionState
```

ConnectionState tells what the handshake agreed on.

```
func (c Conn) Fd() int32
```

Fd is the file descriptor, for std/http.

```
func (c Conn) Handshake() Result[void]
```

Handshake agrees on keys and, for a client, checks the server's certificate.
Reads and writes do it by themselves. After a timeout it can go on.

```
func (c Conn) LocalAddr() string
```

LocalAddr is the address of this end.

```
func (c Conn) Read(buf mut []byte) Result[int]
```

Read gives what has arrived, up to len(buf) bytes. 0 means the peer has said
that no more is coming. A connection that ends without that is an error:
somebody may have cut it.

```
func (c Conn) RemoteAddr() string
```

RemoteAddr is the address of the other end.

```
func (c mut Conn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives reads and Handshake d from now to finish. 0 removes the
limit.

```
func (c mut Conn) SetTimeout(d time.Duration)
```

SetTimeout gives reads and writes d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetWriteTimeout(d time.Duration)
```

SetWriteTimeout gives writes d from now to finish. 0 removes the limit.

```
func (c Conn) Write(data []byte) Result[int]
```

Write sends all of data. Writes of several tasks may mix.

```
func (c Conn) WriteBoth(a []byte, b []byte) Result[int]
```

WriteBoth sends a then b, together where it can.

```
func (c Conn) WriteString(s string) Result[int]
```

WriteString sends all of s. It blocks, and returns Err on failure or when
the write timeout passes.

```
type ConnectionState struct {
	Version int
	CipherSuite string
	NegotiatedProtocol string
	ServerName string
}
```

ConnectionState describes a connection after its handshake.

```
type Dialer struct { /* unexported fields */ }
```

Dialer makes client connections with one Config, which it reads only once:
cheaper than Dial for many. Tasks can share it, and clone gives another
handle.

```
func (r Dialer) Dial(network string, address string, d time.Duration) Result[Conn]
```

Dial connects and does the handshake, within d if that is above 0.

```
type Listener struct { /* unexported fields */ }
```

Listener takes incoming encrypted connections. Dropping it closes it.

```
func (l Listener) Accept() Result[Conn]
```

Accept blocks until a connection arrives. It doesn't wait for the handshake,
which is part of the connection's first read or write, so that a slow client
holds up nobody else.

```
func (l Listener) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (l mut Listener) Close()
```

Close closes the listener now.

```
func (l mut Listener) SetTimeout(d time.Duration)
```

SetTimeout limits how long Accept calls wait, from now.

```
func (l Listener) Shutdown()
```

Shutdown makes Accept fail, including one another task is in.

## package encoding/base64

Package base64 is RFC 4648. base64.StdEncoding, URLEncoding, RawStdEncoding
and RawURLEncoding are written as in Go.

```
func RawStdEncoding() Encoding
```

RawStdEncoding is StdEncoding without padding.

```
func RawURLEncoding() Encoding
```

RawURLEncoding is URLEncoding without padding.

```
func StdEncoding() Encoding
```

StdEncoding uses + and / and pads with =.

```
func URLEncoding() Encoding
```

URLEncoding uses - and _, for URLs and file names, and pads with =.

```
type Encoding struct { /* unexported fields */ }
```

Encoding is one of the four forms of base64.

```
func (e Encoding) DecodeString(s string) Result[[]byte]
```

DecodeString decodes s, skipping newlines as Go does. Anything else that is
not base64 of this form is Err.

```
func (e Encoding) EncodeToString(src []byte) string
```

EncodeToString encodes src.

```
func (e Encoding) EncodedLen(n int) int
```

EncodedLen is the length of the encoding of n bytes.

## package encoding/csv

Package csv reads and writes comma separated values, RFC 4180, as Go does.

	r := csv.NewReader(text)
	for {
		record := r.Read()?
		match record { Some(fields) => ... None => break }
	}

```
func NewReader(data string) Reader
```

NewReader reads a copy of data, with commas between fields.

```
func NewWriter(out os.File) Writer
```

NewWriter writes records to out, keeping its own handle on the file.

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

## package encoding/hex

Package hex reads and writes hexadecimal.

```
func DecodeString(s string) Result[[]byte]
```

DecodeString is the bytes that s spells, two digits each, in either case.
An odd length or another character is Err.

```
func Dump(data []byte) string
```

Dump is the form of hexdump -C.

```
func EncodeToString(src []byte) string
```

EncodeToString writes each byte as two digits.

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

## package hash/crc32

Package crc32 is the CRC-32 checksum with the IEEE polynomial, eight bytes at a
time.

```
const Size = 4
```

bytes in a checksum

```
func ChecksumIEEE(data []byte) uint32
```

ChecksumIEEE is the checksum of data.

```
func Update(crc uint32, data []byte) uint32
```

Update adds data to a checksum.

## package http

Package http: an HTTP/1.1 server and client on std net, and with crypto/tls
for https.

```
func Get(url string) Result[Response]
```

Get fetches a URL with a client of its own. Use a Client to reuse
connections.

```
func NewClient() Client
```

NewClient is a Client that trusts the system's certificate authorities, with a 30 second timeout, at most 10 redirects,
bodies up to 100 MB and 16 idle connections per host.

```
func NewRequest(method string, url string) ClientRequest
```

NewRequest is a request with a method and an http:// or https:// URL, and no headers or
body. A bad URL makes Do return Err.

```
func NewServer() Server
```

NewServer is a Server without routes: headers up to 64 KB, bodies up to
10 MB, and timeouts of 10 to 60 seconds.

```
func Post(url string, content_type string, body []byte) Result[Response]
```

Post is Client.Post with a client of its own.

```
func QueryEscape(s string) string
```

QueryEscape makes a string safe to put in a query or a path segment. A space
becomes %20, where Go's url.QueryEscape writes +.

```
func StatusText(code int) string
```

StatusText is the reason phrase of a status code.

```
type Client struct {
	Timeout time.Duration
	MaxRedirects int
	MaxBodyBytes int
	MaxIdlePerHost int
	TLS tls.Config
	// unexported fields
}
```

Client keeps connections for reuse. Share one between tasks.

```
func (c Client) CloseIdle()
```

CloseIdle drops the connections kept for reuse.

```
func (c Client) Do(r ClientRequest) Result[Response]
```

Do sends a request and reads the whole response, following redirects. A
status such as 404 is not an error.

```
func (c Client) Get(url string) Result[Response]
```

Get fetches a URL. It blocks until the body is read, and returns Err if the
exchange fails; a status such as 404 is not an error.

```
func (c Client) Post(url string, content_type string, body []byte) Result[Response]
```

Post sends body to a URL with the given Content-Type. It blocks, and returns
Err as Get does.

```
type ClientRequest struct {
	Method string
	URL string
	Body []byte
	// unexported fields
}
```

ClientRequest is a request to send. Make one with NewRequest.

```
func (r mut ClientRequest) SetHeader(name string, value string)
```

SetHeader adds a header line. Host and the framing headers are the
client's to set. A bad name or value makes Do fail.

```
type Request struct {
	Method string
	Path string
	Query string
	Proto string
	Body []byte
	RemoteAddr string
	// unexported fields
}
```

Request is what a client sent, as handed to a handler.

```
func (r Request) Header(name string) &string
```

Header gives the first value of a header, "" if it isn't there. The name's
case doesn't matter.

```
func (r Request) Param(name string) &string
```

Param gives what the route's {name} matched, decoded.

```
func (r Request) QueryParam(name string) Option[string]
```

QueryParam gives the first value of name in the query, decoded.

```
type Response struct {
	Status int
	Proto string
	URL string
	Body []byte
	// unexported fields
}
```

Response is what a server answered. The body has been read already.

```
func (r Response) Header(name string) &string
```

Header gives the first value of a header, "" if it isn't there.

```
func (r Response) Text() string
```

Text is the body as a string.

```
type ResponseWriter struct { /* unexported fields */ }
```

ResponseWriter collects a response. It is sent with a Content-Length when the
handler returns, or in chunks once more than 64 KiB has been written or
Flush is called.

```
func (w mut ResponseWriter) Error(code int, message string)
```

Error replaces the response with a plain message.

```
func (w mut ResponseWriter) Flush() Result[void]
```

Flush sends what has been written so far.

```
func (w mut ResponseWriter) SetHeader(name string, value string)
```

SetHeader adds a header line. Names and values with line breaks or other
control bytes are refused, as are the framing headers the server sets.
"Connection: close" ends the connection after this response.

```
func (w mut ResponseWriter) Write(data []byte) Result[int]
```

Write adds to the body. With WriteString it makes the writer an io.Writer and
a target for fmt.Fprintf.

```
func (w mut ResponseWriter) WriteHeader(code int)
```

WriteHeader sets the status code, 200 if never called.

```
func (w mut ResponseWriter) WriteString(s string)
```

WriteString adds s to the response body. More than 64 KB is flushed to the
client as it goes.

```
type Server struct {
	MaxHeaderBytes int
	MaxBodyBytes int
	MaxConns int
	ReadHeaderTimeout time.Duration
	ReadTimeout time.Duration
	WriteTimeout time.Duration
	IdleTimeout time.Duration
	ShutdownTimeout time.Duration
	// unexported fields
}
```

Server routes requests to handlers, within the limits in its fields.

```
func (s mut Server) Handle(pattern string, handler own func(Request, mut ResponseWriter) Result[void])
```

Handle adds a route. A pattern is "/path" or "METHOD /path"; a segment
"{name}" matches any one segment and a final "{name...}" the rest. The most
literal match wins. A bad pattern panics.

```
func (s Server) ListenAndServe(address string) Result[void]
```

ListenAndServe listens on a TCP address and serves. It blocks, and returns
Err if it cannot listen or accepting fails.

```
func (s Server) ListenAndServeTLS(address string, certFile string, keyFile string) Result[void]
```

ListenAndServeTLS is ListenAndServe for https, with a certificate and its key
from PEM files.

```
func (s Server) Serve(l net.Listener) Result[void]
```

Serve is ServeUntil with no stop signal.

```
func (s Server) ServeTLS(l own net.Listener, certFile string, keyFile string) Result[void]
```

ServeTLS serves https on l, with a certificate (followed by any intermediate
ones) and its key from PEM files.

```
func [T any] (s Server) ServeTLSUntil(l tls.Listener, stop chan T) Result[void]
```

ServeTLSUntil is ServeUntil for https.

```
func [T any] (s Server) ServeUntil(l net.Listener, stop chan T) Result[void]
```

ServeUntil accepts connections until a value is sent on stop, which may come
from signal.Notify, or it is closed. Then requests in progress get
ShutdownTimeout to finish and idle connections are closed. Each connection is
a task.

## package io

Package io: the interfaces byte streams share, and helpers over them.
os.File, net.Conn and bufio's sources all go through these.

```
func Copy(dst mut Writer, src mut Reader) Result[int]
```

Copy moves everything from src to dst and returns the number of bytes.

```
func ReadAll(r mut Reader) Result[[]byte]
```

ReadAll reads to the end of the stream.

```
func ReadFull(r mut Reader, buf mut []byte) Result[int]
```

ReadFull fills buf. The result is short only if the stream ended.

```
type Reader interface {
	mut Read(buf mut []byte) Result[int]
}
```

Reader fills at most len(buf) bytes of buf and returns how many. 0 means the
end of the stream; a count outside 0..len(buf) stops whoever is reading.

```
type Writer interface {
	mut Write(data []byte) Result[int]
}
```

Writer writes all of data, or returns an error.

## package json

Package json reads and writes JSON. Encode and Decode are compiled for each
type they are used with: no reflection. Struct fields map to their names, or
to `json:"name,omitempty"` tags; only exported fields take part.

Enums have no JSON form of their own. A variant without payload is its name,
"Empty"; one with a payload is an object, {"Circle":2}; several payloads are
a list, {"Rect":[1,2]}.

```
func Decode[T any](text string) Result[T]
```

Decode reads one JSON value into a T. Unknown object keys are ignored and
missing ones leave the zero value.

```
func Encode[T any](v T) string
```

Encode is the compact JSON of v. It panics on a NaN or infinite float.

```
func EncodeIndent[T any](v T, prefix string, indent string) string
```

EncodeIndent is Encode with every element on its own line, as Go's
MarshalIndent.

```
func Indent(text string, prefix string, indent string) string
```

Indent rewrites compact or spaced JSON with one element per line.

```
func Parse(text string) Result[Value]
```

Parse reads any JSON value.

```
func Valid(text string) bool
```

Valid reports whether text is one JSON value.

```
type Value enum {
	Null
	Bool(bool)
	Int(int)
	Float(float64)
	Str(string)
	Array([]Value)
	Object(map[string]Value)
}
```

Value is any JSON value: match on it, or use Get, At and the As methods.

```
func (v Value) AsBool() Option[bool]
```

AsBool is a boolean, or None.

```
func (v Value) AsFloat() Option[float64]
```

AsFloat accepts either kind of number.

```
func (v Value) AsInt() Option[int]
```

AsInt is a number held as an int, or None. A number written with a fraction
or exponent is a Float.

```
func (v Value) AsString() Option[&string]
```

AsString borrows the text of a string, or is None.

```
func (v Value) At(i int) Option[&Value]
```

At is the element of an array.

```
func (v Value) Get(key string) Option[&Value]
```

Get is the member of an object, or None if v isn't an object or has none.

```
func (v Value) IsNull() bool
```

IsNull reports whether v is null.

```
func (v Value) Len() int
```

Len is the number of elements of an array or members of an object, else 0.

```
func (v Value) String() string
```

String is the compact JSON of the value.

## package log

Package log writes timestamped lines to standard error, in the form of Go's
log and default slog: "2009/11/10 23:00:00 INFO served path=/x ms=3".

log.Debug, Info, Warn and Error take a message and key, value pairs;
log.Print, Println, Printf, Fatal, Fatalf, Panic and Panicf are Go's log.
They are expanded at compile time, and arguments of a disabled level are not
evaluated.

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

```
func Warn(msg string, keyValues ...any)
```

Warn writes a line at LevelWarn: the message, then key=value pairs. Nothing is
evaluated if the level is disabled.

```
type Level int
```

Level is how severe a message is, with the values of Go's slog.

## package maps

Package maps works on maps of any types. Keys come in the order they were
added; slices.Sorted(maps.Keys(m)) sorts them.

```
func Clone[K comparable, V any](m map[K]V) map[K]V
```

Clone is a copy of m with clones of its keys and values.

```
func Copy[K comparable, V any](dst mut map[K]V, src map[K]V)
```

Copy adds every entry of src to dst, replacing what dst had.

```
func DeleteFunc[K comparable, V any](m mut map[K]V, del func(K, V) bool)
```

DeleteFunc removes the entries for which del returns true.

```
func Equal[K comparable, V comparable](a map[K]V, b map[K]V) bool
```

Equal reports whether a and b have the same keys with equal values.

```
func Keys[K comparable, V any](m map[K]V) []K
```

Keys is a new list of clones of the keys, in the order they were added.

```
func Values[K comparable, V any](m map[K]V) []V
```

Values is a new list of clones of the values, in the order of their keys.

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

## package net

Package net: TCP, UDP and Unix sockets. A call that would block parks the
task, not the thread, and returns early with an error if the task's scope is
cancelled. Sockets close when dropped. Package crypto/tls encrypts connections.

```
func Dial(network string, address string) Result[Conn]
```

Dial connects to "host:port" ("tcp", "udp") or a path ("unix").

```
func DialTimeout(network string, address string, d time.Duration) Result[Conn]
```

DialTimeout is Dial with a limit on the lookup and the connect together.

```
func IsCancelled(e error) bool
```

IsCancelled reports whether the task's scope was cancelled.

```
func IsTimeout(e error) bool
```

IsTimeout reports whether an error came from a deadline passing.

```
func Listen(network string, address string) Result[Listener]
```

Listen accepts on "host:port" ("tcp"; ":0" picks a port) or a path
("unix"), which is removed when the listener closes.

```
func ListenPacket(network string, address string) Result[PacketConn]
```

ListenPacket opens a UDP socket on "host:port".

```
func LookupHost(name string) Result[[]string]
```

LookupHost gives the IP addresses of a name.

```
type Conn struct { /* unexported fields */ }
```

Conn is a connected stream. Its methods only borrow it, so one task may
read while another writes. An io.Reader and io.Writer.

```
func (c mut Conn) Close()
```

Close closes the connection now rather than when c is dropped.

```
func (c Conn) CloseRead() Result[void]
```

CloseRead makes reads, including one another task is in, return 0.

```
func (c Conn) CloseWrite() Result[void]
```

CloseWrite tells the peer no more is coming; reading still works.

```
func (c Conn) Fd() int32
```

Fd is the file descriptor, for std/http.

```
func (c Conn) LocalAddr() string
```

LocalAddr is the address of this end.

```
func (c Conn) Read(buf mut []byte) Result[int]
```

Read gives what has arrived, up to len(buf) bytes. 0 means the peer closed
its side.

```
func (c Conn) RemoteAddr() string
```

RemoteAddr is the address of the other end.

```
func (c mut Conn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives reads d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetTimeout(d time.Duration)
```

SetTimeout gives reads and writes d from now to finish. 0 removes the limit.

```
func (c mut Conn) SetWriteTimeout(d time.Duration)
```

SetWriteTimeout gives writes d from now to finish. 0 removes the limit.

```
func (c Conn) Share() Conn
```

Share gives a second handle on the same connection, which stays open until
both are closed.

```
func (c Conn) Write(data []byte) Result[int]
```

Write sends all of data.

```
func (c Conn) WriteBoth(a []byte, b []byte) Result[int]
```

WriteBoth sends a then b with one system call where it can, so that a header
and a large body need not be joined first.

```
func (c Conn) WriteString(s string) Result[int]
```

WriteString sends all of s. It blocks, and returns Err on failure or when
the write timeout passes.

```
type Listener struct { /* unexported fields */ }
```

Listener takes incoming connections. Dropping it closes it.

```
func (l Listener) Accept() Result[Conn]
```

Accept blocks until a connection arrives. It returns Err after Shutdown or
when the time set by SetTimeout passes.

```
func (l Listener) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (l mut Listener) Close()
```

Close closes the listener now, and removes the file of a unix one.

```
func (l mut Listener) SetTimeout(d time.Duration)
```

SetTimeout limits how long Accept calls wait, from now.

```
func (l Listener) Shutdown()
```

Shutdown makes Accept fail, including one another task is in. The socket is
closed when the listener is dropped.

```
type PacketConn struct { /* unexported fields */ }
```

PacketConn is a UDP socket. Dropping it closes it.

```
func (c PacketConn) Addr() string
```

Addr is the address listened on, with the port that was picked.

```
func (c PacketConn) ReadFrom(buf mut []byte) Result[(int, string)]
```

ReadFrom takes one datagram: its length (cut to len(buf)) and the sender.

```
func (c mut PacketConn) SetReadTimeout(d time.Duration)
```

SetReadTimeout gives ReadFrom d from now to finish. 0 removes the limit.

```
func (c PacketConn) WriteTo(data []byte, address string) Result[int]
```

WriteTo sends one datagram to "host:port".

## package os

Package os: arguments, environment, files and directories.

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

```
func AppendFile(path string, data string) Result[void]
```

AppendFile adds data to the end of the file at path, creating it if needed.

```
func Args() []string
```

Args is the command line, the program's own name first.

```
func Chdir(path string) Result[void]
```

Chdir changes the working directory of the whole process.

```
func Chmod(path string, mode FileMode) Result[void]
```

Chmod sets the permission, setuid, setgid and sticky bits of a file.

```
func CopyFile(src string, dst string) Result[void]
```

CopyFile copies src over dst, keeping the permissions of a new dst.

```
func Create(path string) Result[File]
```

Create opens for writing, emptying the file.

```
func CreateTemp(dir string, pattern string) Result[(File, string)]
```

CreateTemp makes and opens a new file in dir ("" is TempDir) and returns it
with its path. The random part replaces the last "*" of pattern.

```
func Exists(path string) bool
```

Exists reports whether Stat succeeds: false also when the file cannot be
looked at.

```
func Exit(code int)
```

Exit ends the program with the status code. Deferred calls are not run.

```
func Getenv(name string) Option[string]
```

Getenv is the value of an environment variable, or None if it is not set.

```
func Getpid() int
```

Getpid is the id of this process.

```
func Getwd() Result[string]
```

Getwd is the working directory.

```
func Hostname() Result[string]
```

Hostname is the name of the machine.

```
func Lstat(path string) Result[FileInfo]
```

Lstat describes a symbolic link itself.

```
func Mkdir(path string) Result[void]
```

Mkdir makes one directory.

```
func MkdirAll(path string) Result[void]
```

MkdirAll makes a directory and any parents it needs. One that is there
already is fine.

```
func MkdirTemp(dir string, pattern string) Result[string]
```

MkdirTemp makes a new directory and returns its path.

```
func NewFile(fd int) File
```

NewFile wraps an open descriptor, which is closed with the File.

```
func Open(path string) Result[File]
```

Open opens for reading.

```
func OpenAppend(path string) Result[File]
```

OpenAppend opens for writing at the end, creating the file if needed.

```
func OpenFile(path string, flags int, perm FileMode) Result[File]
```

OpenFile is the general form of Open and Create: flags are O_RDONLY and
friends, perm the permissions of a file it makes.

```
func ReadDir(path string) Result[[]string]
```

ReadDir lists the names in a directory, sorted.

```
func ReadDirEntries(path string) Result[[]DirEntry]
```

ReadDirEntries lists a directory, sorted by name. Unlike a Stat of each
name, telling directories from files costs no further system call.

```
func ReadFile(path string) Result[[]byte]
```

ReadFile reads a whole file.

```
func ReadTextFile(path string) Result[string]
```

ReadTextFile reads a whole file as a string, without a second copy.

```
func Readlink(path string) Result[string]
```

Readlink is what a symbolic link points to; Err if path is not one.

```
func Remove(path string) Result[void]
```

Remove deletes a file or an empty directory.

```
func RemoveAll(path string) Result[void]
```

RemoveAll removes a path and everything under it. A missing path is fine.

```
func Rename(oldPath string, newPath string) Result[void]
```

Rename moves a file, replacing newPath if it exists.

```
func Stat(path string) Result[FileInfo]
```

Stat describes a file, following symbolic links.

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
func Symlink(target string, path string) Result[void]
```

Symlink makes path a symbolic link to target.

```
func TempDir() string
```

TempDir is $TMPDIR, or /tmp.

```
func UserHomeDir() Result[string]
```

UserHomeDir is $HOME, or Err if that is not set.

```
func Walk(root string, visit func(string, FileInfo) WalkAction) Result[void]
```

Walk calls visit for root and everything under it, names in order, without
following symbolic links. The first error reading a directory ends the walk.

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

```
type Signal int
```

A Signal is received from a channel made by os/signal. Its number is Linux's
on every system.

```
func (s Signal) String() string
```

String names the signal, as Go does.

```
type WalkAction enum {
	Continue
	SkipDir
	Stop
}
```

What Walk's function says to do next.

## package os/exec

Package exec runs other programs.

	out := exec.Run("git", "status")?        // captured output and exit code

	cmd := exec.Command("sort", "-r")
	cmd.Stdin = "a\nb\n"
	out := cmd.Run()?

	p := exec.Command("tail", "-f", path).Start()?   // streaming
	sc := bufio.NewScanner(p.Stdout)

```
func Command(name string, args ...string) Cmd
```

Command is a Cmd for a program and its arguments. Nothing runs yet.

```
func LookPath(name string) Result[string]
```

LookPath finds a program as Run would.

```
func Run(name string, args ...string) Result[Output]
```

Run is Command(name, args...).Run().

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

```
func (c Cmd) Run() Result[Output]
```

Run runs the program to completion and collects what it wrote. A non-zero
exit status is not an error: see Output.Code and Check. In a cancelled scope
the program is killed.

```
func (c Cmd) Start() Result[Process]
```

Start runs the program in the background. Read Stdout to the end before Wait,
or a program with much to say never finishes.

```
func (c Cmd) StartAll() Result[Process]
```

StartAll is Start with standard error on a pipe too.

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

```
func (p Process) Signal(sig int) Result[void]
```

Signal sends a signal to the program; Err if that fails. After Wait it does
nothing.

```
func (p mut Process) Wait() Result[int]
```

Wait closes Stdin, waits for the program and returns its exit status.

## package os/signal

Package signal receives operating system signals on channels.

	stop := signal.Notify(os.Interrupt, os.SIGTERM)
	select {
	case <-stop:
		...
	}

```
func Ignore(sigs ...os.Signal)
```

Ignore makes these signals have no effect on the program.

```
func Notify(sigs ...os.Signal) chan os.Signal
```

Notify returns a channel that receives these signals, which no longer end the
program. With several channels for one signal, one of them gets it.

```
func Reset(sigs ...os.Signal)
```

Reset gives the signals their usual effect again.

## package path

Package path handles slash separated file paths. Functions that only cut a
path return a borrowed window and allocate nothing.

```
func Abs(p string) Result[string]
```

Abs is the path from the root, cleaned.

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
func Glob(pattern string) Result[[]string]
```

Glob lists the files that match a pattern, in order. Only a bad pattern is an
error.

```
func IsAbs(p string) bool
```

IsAbs reports whether p starts at the root.

```
func Join(a string, b string) string
```

Join puts a slash between two paths and cleans the result. An empty part is
left out.

```
func Match(pattern string, name string) Result[bool]
```

Match reports whether name matches a shell pattern as a whole: *, ?, [a-z],
[^abc] and \ escapes; neither * nor ? crosses a slash.

```
func Rel(base string, target string) Result[string]
```

Rel is the path that leads from base to target: Join(base, Rel) names the
same file as target.

```
func Split(p string) (&string, &string)
```

Split cuts after the last slash: Split("a/b/c") is "a/b/" and "c".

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
func parallel_mut[T any](xs mut []T, f func(mut T))
```

parallel_mut calls f on every element of xs, on all CPUs.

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
	table rawptr[uint32]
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
func (m mut Map[K, V]) reserve(n int)
```

reserve makes room for n entries in all, so that adding them moves nothing.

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
func (m Mutex[T]) get() T
```

get returns a copy of the value.

```
func (m Mutex[T]) set(v own T)
```

set replaces the value. The old one is dropped after the lock is released.

```
func [T any, U __owned] (m Mutex[T]) with(f func(mut T) U) U
```

with runs f while holding the lock and returns what f does, if anything.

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
func [T any] (o own Option[&T]) cloned() Option[T]
```

cloned turns a borrow of a value into a copy of it: xs.last().cloned().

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
func (s Shared[T]) same(other Shared[T]) bool
```

same reports whether both are owners of one value.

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
	msg *string
}
```

An error is one pointer, so that a Result is as small as its value allows.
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
func [T __copy] (xs mut []T) chunks_mut(n int) __Chunks[T, &mut T]
```

chunks_mut lends xs as windows of n elements, the last one maybe shorter,
that can be changed at the same time.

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

sort puts the list in ascending order, NaNs first as in Go. The order of
equal elements is not kept.

```
func [T any] (s mut []T) sort_by(less func(T, T) bool)
```

sort_by orders the list with less. The order of equal elements is not kept.

```
func [T __copy] (xs mut []T) split_at_mut(i int) (__Window[T, &T], __Window[T, &T])
```

split_at_mut lends xs as two windows, xs[:i] and xs[i:], that can be changed
at the same time.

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

## package regexp

Package regexp has Go's syntax (RE2) and leftmost-first matching, in time
linear in the input. Matching works on UTF-8 bytes. A Regexp is never
written after Compile, so any number of tasks may use one.

Not supported: \p and \P classes.

```
func Compile(expr string) Result[Regexp]
```

Compile reads an expression.

```
func MatchString(pattern string, s string) Result[bool]
```

MatchString compiles an expression and matches once.

```
func MustCompile(expr string) Regexp
```

MustCompile is Compile for expressions written in the program.

```
func QuoteMeta(s string) string
```

QuoteMeta escapes every character that means something in an expression.

```
type Regexp struct { /* unexported fields */ }
```

Regexp is a compiled expression, made by Compile or MustCompile.

```
func (re Regexp) FindAllString(s string, n int) []string
```

FindAllString copies the text of the matches that don't overlap, at most n
of them if n >= 0. The list is empty when there is none.

```
func (re Regexp) FindAllStringIndex(s string, n int) [](int, int)
```

FindAllStringIndex lists the matches that don't overlap, at most n of them if
n >= 0.

```
func (re Regexp) FindAllStringSubmatch(s string, n int) [][]string
```

FindAllStringSubmatch is FindAllString with the groups: each entry is the
match followed by the text of every group.

```
func (re Regexp) FindString(s string) Option[string]
```

FindString is the leftmost match.

```
func (re Regexp) FindStringIndex(s string) Option[(int, int)]
```

FindStringIndex is where the leftmost match starts and ends.

```
func (re Regexp) FindStringSubmatch(s string) Option[[]string]
```

FindStringSubmatch is the text of the match and of each group.

```
func (re Regexp) FindStringSubmatchIndex(s string) Option[[]int]
```

FindStringSubmatchIndex gives the start and end of the leftmost match and of
each group; -1 for a group that took no part.

```
func (re Regexp) MatchString(s string) bool
```

MatchString reports whether s contains a match.

```
func (re Regexp) NumSubexp() int
```

NumSubexp is the number of parenthesised groups that capture.

```
func (re Regexp) ReplaceAllLiteralString(src string, repl string) string
```

ReplaceAllLiteralString replaces every match with repl as it stands.

```
func (re Regexp) ReplaceAllString(src string, repl string) string
```

ReplaceAllString replaces every match with repl, in which $1 or ${name} is
the text of a group.

```
func (re Regexp) ReplaceAllStringFunc(src string, f func(string) string) string
```

ReplaceAllStringFunc replaces every match with what f returns for it.

```
func (re Regexp) Split(s string, n int) []string
```

Split cuts s at the matches, into at most n pieces if n >= 0.

```
func (re Regexp) String() string
```

String is the expression the Regexp was compiled from.

```
func (re Regexp) SubexpIndex(name string) int
```

SubexpIndex is the number of the first group with this name, or -1.

```
func (re Regexp) SubexpNames() []string
```

SubexpNames lists the group names; the entry 0 and unnamed groups are "".

## package slices

Package slices works on lists of any element. Lists also have sort, reverse,
contains, index, map, filter and fold as methods.

```
func BinarySearch[T ordered](xs []T, x T) (int, bool)
```

BinarySearch returns where x is, or would be, and whether it is there.

```
func BinarySearchFunc[T any, U any](xs []T, target U, cmp func(T, U) int) (int, bool)
```

BinarySearchFunc is BinarySearch in a list ordered by cmp, which says
whether an element is before (negative), at (0) or after the target.

```
func Clone[T any](xs []T) []T
```

Clone is a new list with clones of the elements.

```
func Compact[T comparable](xs mut []T)
```

Compact drops elements equal to the one before them.

```
func Concat[T any](lists ...[]T) []T
```

Concat is a new list with clones of the elements of every list in turn.

```
func Contains[T comparable](xs []T, v T) bool
```

Contains reports whether v is in xs.

```
func ContainsFunc[T any](xs []T, f func(T) bool) bool
```

ContainsFunc reports whether f accepts any element.

```
func Equal[T comparable](a []T, b []T) bool
```

Equal reports whether a and b have equal elements in the same order.

```
func Index[T comparable](xs []T, v T) int
```

Index is where v first is, or -1.

```
func IndexFunc[T any](xs []T, f func(T) bool) int
```

IndexFunc is where the first element that f accepts is, or -1.

```
func IsSorted[T ordered](xs []T) bool
```

IsSorted reports whether no element is less than the one before it.

```
func Max[T ordered](xs []T) T
```

Max is a clone of the largest element, or a NaN if there is one. It panics on an
empty list.

```
func MaxFunc[T any](xs []T, cmp func(T, T) int) Option[&T]
```

MaxFunc borrows the first of the largest elements, or is None for an empty
list.

```
func Min[T ordered](xs []T) T
```

Min is a clone of the smallest element, or a NaN if there is one. It panics on an
empty list.

```
func MinFunc[T any](xs []T, cmp func(T, T) int) Option[&T]
```

MinFunc borrows the first of the smallest elements, or is None for an empty
list.

```
func Reverse[T any](xs mut []T)
```

Reverse reverses a list in place.

```
func Sort[T ordered](xs mut []T)
```

Sort sorts a list in place, NaNs first.

```
func SortFunc[T any](xs mut []T, cmp func(T, T) int)
```

SortFunc sorts by cmp, which is negative, zero or positive as a is before,
with or after b.

```
func SortStableFunc[T any](xs mut []T, cmp func(T, T) int)
```

SortStableFunc keeps equal elements in their order.

```
func Sorted[T ordered](xs own []T) []T
```

Sorted sorts a list it is given and hands it back, as in
slices.Sorted(maps.Keys(m)).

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
func Cut(s string, sep string) Option[(&string, &string)]
```

Cut splits s around the first sep: the text before it and the text after.
It is None if sep is not in s.

	if Some((key, value)) := strings.Cut(line, "=") { .. }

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
func LastIndexByte(s string, c byte) int
```

LastIndexByte is the position of the last byte c in s, or -1.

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
func [T any, U __owned] (m RWMutex[T]) Read(f func(T) U) U
```

Read runs f while holding the lock for reading and returns what f does, if
anything; other readers may run too.

```
func [T any, U __owned] (m RWMutex[T]) Write(f func(mut T) U) U
```

Write runs f, which may change the value, while holding the lock alone, and
returns what f does, if anything.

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
func (t mut B) Errorf(format string, args ...any)
```

Errorf is Error of the formatted text.

```
func (b mut B) Fatal(msg string)
```

Fatal prints msg and ends the benchmark at once as failed.

```
func (t mut B) Fatalf(format string, args ...any)
```

Fatalf is Fatal of the formatted text.

```
func (b mut B) Log(msg string)
```

Log prints msg.

```
func (t mut B) Logf(format string, args ...any)
```

Logf is Log of the formatted text.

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
func (t mut T) Errorf(format string, args ...any)
```

Errorf is Error of the formatted text.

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
func (t mut T) Fatalf(format string, args ...any)
```

Fatalf is Fatal of the formatted text.

```
func (t mut T) Log(msg string)
```

Log prints msg.

```
func (t mut T) Logf(format string, args ...any)
```

Logf is Log of the formatted text.

## package text/tabwriter

Package tabwriter lines up tab separated columns, by Go's rules: a cell ends
at a tab, and a column is as wide as the widest cell in a run of lines that
have it. The text after a line's last tab isn't part of a column.

	w := tabwriter.NewWriter(os.Stdout, 0, 8, 1, ' ', 0)
	fmt.Fprintf(w, "name\tsize\t\n")
	w.Flush()

```
const AlignRight uint = 4
```

flag: pad cells on the left

```
const Debug uint = 32
```

flag: print '|' between columns

```
func NewWriter(out os.File, minwidth int, tabwidth int, padding int, padchar byte, flags uint) Writer
```

NewWriter writes to out, as Go's tabwriter.NewWriter does. A negative size
panics.

```
type Writer struct { /* unexported fields */ }
```

Writer collects text; Format or Flush lines its columns up.

```
func (w mut Writer) Flush() Result[void]
```

Flush writes the lined up text to the file.

```
func (w mut Writer) Format() string
```

Format returns what was written with the columns lined up, and empties the
writer.

```
func (w mut Writer) Write(p []byte) Result[int]
```

Write collects p. It never returns Err.

```
func (w mut Writer) WriteString(s string) Result[int]
```

WriteString collects s. It never returns Err.

## package time

Package time. A Duration is a count of nanoseconds; a Time is an instant and
the location it is shown in.

```
const Layout = "01/02 03:04:05PM '06 -0700"
```

the reference time itself

```
const ANSIC = "Mon Jan _2 15:04:05 2006"
```

as C's asctime

```
const UnixDate = "Mon Jan _2 15:04:05 MST 2006"
```

as the date command

```
const RubyDate = "Mon Jan 02 15:04:05 -0700 2006"
```

as Ruby

```
const RFC822 = "02 Jan 06 15:04 MST"
```

RFC 822, zone by name

```
const RFC822Z = "02 Jan 06 15:04 -0700"
```

RFC 822, zone as an offset

```
const RFC850 = "Monday, 02-Jan-06 15:04:05 MST"
```

RFC 850

```
const RFC1123 = "Mon, 02 Jan 2006 15:04:05 MST"
```

RFC 1123, zone by name

```
const RFC1123Z = "Mon, 02 Jan 2006 15:04:05 -0700"
```

RFC 1123, zone as an offset

```
const RFC3339 = "2006-01-02T15:04:05Z07:00"
```

RFC 3339, to the second

```
const RFC3339Nano = "2006-01-02T15:04:05.999999999Z07:00"
```

RFC 3339 with the fraction of a second

```
const Kitchen = "3:04PM"
```

a time of day, 12 hour

```
const Stamp = "Jan _2 15:04:05"
```

a log stamp

```
const StampMilli = "Jan _2 15:04:05.000"
```

a log stamp, milliseconds

```
const StampMicro = "Jan _2 15:04:05.000000"
```

a log stamp, microseconds

```
const StampNano = "Jan _2 15:04:05.000000000"
```

a log stamp, nanoseconds

```
const DateTime = "2006-01-02 15:04:05"
```

date and time

```
const DateOnly = "2006-01-02"
```

a date

```
const TimeOnly = "15:04:05"
```

a time of day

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
const UTC Location = 0
```

offset zero

```
const Local Location = 1
```

the zone of the machine

```
const January Month = iota + 1
```

month 1

```
const (
	February Month = iota + 1
)
```

month 2

```
const (
	March Month = iota + 1
)
```

month 3

```
const (
	April Month = iota + 1
)
```

month 4

```
const (
	May Month = iota + 1
)
```

month 5

```
const (
	June Month = iota + 1
)
```

month 6

```
const (
	July Month = iota + 1
)
```

month 7

```
const (
	August Month = iota + 1
)
```

month 8

```
const (
	September Month = iota + 1
)
```

month 9

```
const (
	October Month = iota + 1
)
```

month 10

```
const (
	November Month = iota + 1
)
```

month 11

```
const (
	December Month = iota + 1
)
```

month 12

```
const Sunday Weekday = iota
```

day 0 of the week

```
const (
	Monday Weekday = iota
)
```

day 1 of the week

```
const (
	Tuesday Weekday = iota
)
```

day 2 of the week

```
const (
	Wednesday Weekday = iota
)
```

day 3 of the week

```
const (
	Thursday Weekday = iota
)
```

day 4 of the week

```
const (
	Friday Weekday = iota
)
```

day 5 of the week

```
const (
	Saturday Weekday = iota
)
```

day 6 of the week

```
func After(d Duration) chan Time
```

After returns a channel that yields the time once, after d. It costs one
allocation and no task.

```
func Date(year int, month Month, day int, hour int, min int, sec int, nsec int, loc Location) Time
```

Date is the time with these fields in loc. Values out of range carry over, as
in Go: 32 October is 1 November.

```
func FixedZone(name string, offset int) Location
```

FixedZone is a zone offset seconds east of UTC. The name isn't kept: such a
zone prints as its offset.

```
func NewTicker(d Duration) Ticker
```

NewTicker is a Ticker with the period d. It panics if d <= 0.

```
func Now() Time
```

Now is the current time.

```
func Parse(layout string, value string) Result[Time]
```

Parse reads a time written in a layout. Without a zone in the layout the
time is UTC.

```
func ParseDuration(s string) Result[Duration]
```

ParseDuration reads "300ms", "-1.5h" or "2h45m".

```
func ParseInLocation(layout string, value string, loc Location) Result[Time]
```

ParseInLocation is Parse with loc as the zone of a value that names none.

```
func Since(t Time) Duration
```

Since is the time passed since t.

```
func Sleep(d Duration)
```

Sleep blocks the task for d; not at all if d <= 0.

```
func Tick(d Duration) chan Time
```

Tick is a ticker's channel, for a loop that never stops it.

```
func Unix(sec int, nsec int) Time
```

Unix is the local time sec seconds and nsec nanoseconds after 1970.

```
func UnixMicro(us int) Time
```

UnixMicro is the local time us microseconds after 1970.

```
func UnixMilli(ms int) Time
```

UnixMilli is the local time ms milliseconds after 1970.

```
func Until(t Time) Duration
```

Until is the time left until t.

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
func (d Duration) Abs() Duration
```

Abs is d without its sign; the most negative Duration gives the largest.

```
func (d Duration) Hours() float64
```

Hours is d in hours, with the fraction.

```
func (d Duration) Microseconds() int
```

Microseconds is d in whole microseconds, rounded toward zero.

```
func (d Duration) Milliseconds() int
```

Milliseconds is d in whole milliseconds, rounded toward zero.

```
func (d Duration) Minutes() float64
```

Minutes is d in minutes, with the fraction.

```
func (d Duration) Nanoseconds() int
```

Nanoseconds is d as a count of nanoseconds.

```
func (d Duration) Round(m Duration) Duration
```

Round rounds to the nearest multiple of m, halfway away from zero.

```
func (d Duration) Seconds() float64
```

Seconds is d in seconds, with the fraction.

```
func (d Duration) String() string
```

String prints a Duration as Go does: 1.5s, 2m3s, 450ms.

```
func (d Duration) Truncate(m Duration) Duration
```

Truncate rounds d toward zero to a multiple of m; d itself if m <= 0.

```
type Location int
```

Location says which clock a Time is read on: UTC, Local or a fixed zone.

```
type Month int
```

Month is a month of the year, January being 1.

```
func (m Month) String() string
```

String is the English name of the month.

```
type Ticker struct {
	C chan Time
}
```

A Ticker yields the time on C every period. Ticks nobody takes are dropped.

```
func (t Ticker) Stop()
```

Stop ends the ticks. It does not close C.

```
type Time struct { /* unexported fields */ }
```

Time is a moment, as read by Now.

```
func (t Time) Add(d Duration) Time
```

Add is t moved by d.

```
func (t Time) AddDate(years int, months int, days int) Time
```

AddDate adds calendar years, months and days.

```
func (t Time) After(u Time) bool
```

After reports whether t is later than u.

```
func (t Time) Before(u Time) bool
```

Before reports whether t is earlier than u.

```
func (t Time) Clock() (int, int, int)
```

Clock is the hour, minute and second.

```
func (t Time) Compare(u Time) int
```

Compare is -1, 0 or 1 as t is before, the same instant as, or after u.

```
func (t Time) Date() (int, Month, int)
```

Date is the year, month and day.

```
func (t Time) Day() int
```

Day is the day of the month.

```
func (t Time) Equal(u Time) bool
```

Equal reports whether t and u are the same instant, in whatever zones.

```
func (t Time) Format(layout string) string
```

Format writes the time in a layout such as "2006-01-02 15:04:05".

```
func (t Time) Hour() int
```

Hour is the hour, 0 to 23.

```
func (t Time) In(loc Location) Time
```

In is the same moment read in loc.

```
func (t Time) IsZero() bool
```

IsZero reports whether t is the zero Time: 1 January of year 1, 00:00 UTC.

```
func (t Time) Local() Time
```

Local is the same moment read in the local zone.

```
func (t Time) Location() Location
```

Location is the zone t is read in.

```
func (t Time) MarshalJSON() string
```

MarshalJSON and UnmarshalJSON give a Time the RFC 3339 form Go gives it.

```
func (t Time) Minute() int
```

Minute is the minute, 0 to 59.

```
func (t Time) Month() Month
```

Month is the month of t in its zone.

```
func (t Time) Nanosecond() int
```

Nanosecond is the part of the second, in nanoseconds.

```
func (t Time) Round(d Duration) Time
```

Round rounds to the nearest multiple of d, halfway values up.

```
func (t Time) Second() int
```

Second is the second, 0 to 59.

```
func (t Time) String() string
```

String is Go's form: 2006-01-02 15:04:05.999999999 -0700 MST.

```
func (t Time) Sub(u Time) Duration
```

Sub is t - u, from the monotonic clock when both have a reading of it. It
stops at the largest and smallest Duration.

```
func (t Time) Truncate(d Duration) Time
```

Truncate rounds down to a multiple of d since year 1.

```
func (t Time) UTC() Time
```

UTC is the same moment read in UTC.

```
func (t Time) Unix() int
```

Unix is t in seconds since 1970 UTC.

```
func (t Time) UnixMicro() int
```

UnixMicro is t in microseconds since 1970 UTC.

```
func (t Time) UnixMilli() int
```

UnixMilli is t in milliseconds since 1970 UTC.

```
func (t Time) UnixNano() int
```

UnixNano is t in nanoseconds since 1970 UTC.

```
func (t mut Time) UnmarshalJSON(data string) Result[void]
```

UnmarshalJSON sets t from a quoted RFC 3339 string; null leaves it as it
is. Anything else is Err.

```
func (t Time) Weekday() Weekday
```

Weekday is the day of the week.

```
func (t Time) Year() int
```

Year is the year of t in its zone.

```
func (t Time) YearDay() int
```

YearDay is the day of the year, from 1.

```
func (t Time) Zone() (string, int)
```

Zone is the abbreviation of the zone in effect and its offset in seconds east
of UTC.

```
type Weekday int
```

Weekday is a day of the week, Sunday being 0.

```
func (d Weekday) String() string
```

String is the English name of the day.

## package unicode

Package unicode classifies runes. Draft 0 knows ASCII, Latin-1 and all white
space as Go does; of other letters only the Greek from U+0386 to U+03CE and
the Cyrillic from U+0400 to U+045F. Punctuation is ASCII only.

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
