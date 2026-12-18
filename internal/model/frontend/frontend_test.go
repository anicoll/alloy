package frontend_test

import (
	"testing"

	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

func TestTranslateBasic(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func consume(v []byte) {
	println("consumed")
}

func main() {
	v := make([]byte, 10)
	go consume(v)
	// No wait, so the child might read after release
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) > 0 {
		t.Logf("unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	if len(prog.Functions) == 0 {
		t.Fatal("expected at least one function")
	}

	// The model should detect that consuming without waiting is unsafe
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unsafe consume pattern")
	}
}

func TestTranslateWithWait(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func consume(v []byte, wg *sync.WaitGroup) {
	defer wg.Done()
	println("consumed")
}

func main() {
	var wg sync.WaitGroup
	v := make([]byte, 10)
	wg.Add(1)
	go consume(v, &wg)
	wg.Wait()
	// Now it's safe to read
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) > 0 {
		t.Logf("unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	// The model should detect that waiting makes it safe
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Error("expected sound verdict for safe consume with wait")
	}
}

func TestTranslateChannel(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func main() {
	ch := make(chan int, 1)
	ch <- 42
	// Channel has a value but no receiver
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) > 0 {
		t.Logf("unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	// The model should detect the outstanding channel value
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unreceived channel value")
	}
}