// Package opq stands in for any code the native transformer does not
// instrument: it is outside the single analysed package, so its channel
// operations are never stamped.
package opq

import "sync"

func Send(ch chan<- int)            { ch <- 1 }
func Recv(ch <-chan int) int        { return <-ch }
func SendG[T any](ch chan<- T, v T) { ch <- v }

type Notifier struct{}

func NewNotifier() *Notifier           { return &Notifier{} }
func (*Notifier) Notify(ch chan<- int) { ch <- 1 }

// Sender returns a closure that sends on ch.
func Sender(ch chan<- int) func() { return func() { ch <- 1 } }

type Config struct{ Out chan int }

func Run(c Config) { c.Out <- 1 }

// Serve receives a reply channel from reqs and sends on it.
func Serve(reqs <-chan chan int) { r := <-reqs; r <- 1 }

var (
	mu  sync.Mutex
	reg chan int
)

func Register(ch chan int) { mu.Lock(); reg = ch; mu.Unlock() }
func Fire() {
	mu.Lock()
	c := reg
	mu.Unlock()
	c <- 1
}

func NewConfig(out chan int) Config { return Config{Out: out} }
