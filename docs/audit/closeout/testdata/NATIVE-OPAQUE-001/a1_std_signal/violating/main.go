package main

import (
	opq "github.com/anicoll/alloy/docs/audit/closeout/testdata/NATIVE-OPAQUE-001/helper"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var _ = opq.Send

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan os.Signal, 2)
	signal.Notify(done, syscall.SIGUSR1)
	defer signal.Stop(done)
	go func() {
		syscall.Kill(os.Getpid(), syscall.SIGUSR1)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- syscall.SIGUSR2
	}()
	time.Sleep(150 * time.Millisecond)
	<-done // really receives the uninstrumented message, tracker pairs it with G2's stamp
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
