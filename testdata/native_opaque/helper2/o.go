package o

import (
	"reflect"
	"sync"
)

func SendAny(x any)          { x.(chan int) <- 1 }
func SendRV(x reflect.Value) { x.Send(reflect.ValueOf(1)) }
func SendAnys(xs ...any) {
	for _, x := range xs {
		if c, ok := x.(chan int); ok {
			c <- 1
		}
	}
}
func SendSlice(xs []any)  { SendAnys(xs...) }
func SendFn(f func() any) { f().(chan int) <- 1 }
func Run(f func())        { f() }

type H struct{ C chan int }

func (h *H) Fire() { h.C <- 1 }

var mu sync.Mutex
var Out func()

func Take(f func()) { Out = f }
func Fire()         { Out() }

func MakeAny() any         { c := make(chan int, 1); c <- 7; return c }
func SendTup(a any, n int) { SendAny(a) }
