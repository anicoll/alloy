package main

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// opt/dispatch.go copies the start of an interpreter's loop into the arms of
// its switch. The interpreters here write that start in several ways and run
// random code, most of which ends in a panic; they must do the same as without
// Alloy's optimiser.
const dispatchSource = `package main

import (
	"fmt"
	"os"
	"strconv"
)

type Op enum {
	Push(int)
	Load(int)
	Store(int)
	Add
	Mul
	Swap
	JumpIf(int)
	Jump(int)
	Name(string)
	Halt
}

// checked: pc is checked in the header, and moved there.
func checked(code []Op) int {
	stack, vars := make([]int, 8), make([]int, 4)
	sp, pc, fuel := 0, 0, 200
	for {
		op := &code[pc]
		pc++
		match *op {
			Push(v) => { stack[sp] = v; sp++ }
			Load(i) => { stack[sp] = vars[i]; sp++ }
			Store(i) => { sp--; vars[i] = stack[sp] }
			Add => { sp--; stack[sp - 1] += stack[sp] }
			Mul => { sp--; stack[sp - 1] *= stack[sp] }
			Swap => { t := stack[sp - 1]; stack[sp - 1] = stack[sp - 2]; stack[sp - 2] = t }
			JumpIf(to) => {
				sp--
				fuel--
				if fuel > 0 && stack[sp] != 0 {
					pc = to
				}
			}
			Jump(to) => {
				fuel--
				if fuel < 0 {
					break
				}
				pc = to
			}
			Name(s) => vars[0] += len(s)
			Halt => return vars[0] * 31 + sp
		}
	}
	return sp * 1000 + pc
}

// bounded: the loop has a condition, a counter that moves at the end, and arms
// that skip that. An op is copied out.
func bounded(code []Op) int {
	stack := []int{}
	acc, fuel := 1, 300
	for pc := 0; pc < len(code) && fuel > 0; pc++ {
		fuel--
		op := code[pc].clone()
		match op {
			Push(v) => stack.append(v)
			Load(i) => stack.append(stack[i])
			Store(i) => stack[i] = stack[len(stack) - 1]
			Add => { v := stack.pop().unwrap(); acc += v }
			Mul => { v := stack.pop().unwrap(); acc = acc * v + 1 }
			Swap => { k := len(stack); t := stack[k - 1]; stack[k - 1] = acc; acc = t }
			JumpIf(to) => {
				if acc % 3 == 0 {
					continue
				}
				if acc % 3 == 1 {
					pc = to
				}
			}
			Jump(to) => pc = to
			Name(s) => { fmt.Print(s); acc += len(s) }
			Halt => return acc
		}
	}
	return acc * 7 + len(stack)
}

// numbers: a switch over numbers with a default, pc in a struct, and operands
// in the code.
type Machine struct {
	regs [4]int
	pc   int
	fuel int
}

func numbers(code []int) int {
	m := Machine{regs: [4]int{1, 2, 3, 4}, pc: 0, fuel: 200}
	for m.fuel > 0 {
		m.fuel--
		op := code[m.pc]
		m.pc++
		switch op {
		case 0: m.regs[code[m.pc] & 3] = m.pc
		case 1: m.regs[0] += m.regs[code[m.pc]]
		case 2: m.regs[1] ^= m.regs[code[m.pc] & 3]; m.pc++
		case 3: m.regs[2]--; m.regs[code[m.pc] & 3] *= 3
		case 4: m.pc = code[m.pc]
		case 5:
			if m.regs[2] > 0 {
				m.pc = code[m.pc]
				continue
			}
			m.regs[3]++
		case 6: m.regs[3] += m.regs[m.regs[0] & 7]
		case 7: return m.regs[0] + m.regs[1]
		default: m.regs[0] -= op
		}
	}
	return m.regs[0] ^ m.regs[1] ^ m.regs[2] ^ m.regs[3]
}

func main() {
	nums := []int{}
	for i := 2; i < len(os.Args); i++ {
		nums.append(strconv.Atoi(os.Args[i]).unwrap())
	}
	code := []Op{}
	for i := 0; i + 1 < len(nums); i += 2 {
		v := nums[i + 1]
		switch nums[i] {
		case 0: code.append(Push(v))
		case 1: code.append(Load(v))
		case 2: code.append(Store(v))
		case 3: code.append(Add)
		case 4: code.append(Mul)
		case 5: code.append(Swap)
		case 6: code.append(JumpIf(v))
		case 7: code.append(Jump(v))
		case 8: code.append(Name(fmt.Sprintf("n%d", v)))
		default: code.append(Halt)
		}
	}
	switch os.Args[1] {
	case "0": fmt.Println(checked(code))
	case "1": fmt.Println(bounded(code))
	default: fmt.Println(numbers(nums))
	}
}
`

func TestDispatch(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	src := filepath.Join(t.TempDir(), "main.alloy")
	if err := os.WriteFile(src, []byte(dispatchSource), 0o644); err != nil {
		t.Fatal(err)
	}
	plain, fast := buildCounted(t, src)
	r := rand.New(rand.NewSource(11))
	calls, clean := 900, 0
	if v, err := strconv.Atoi(os.Getenv("DIFFFUZZ_DISPATCH")); err == nil {
		calls = v
		r.Seed(int64(v))
	}
	for n := range calls {
		args := []string{strconv.Itoa(n % 3)}
		length := 1 + r.Intn(14)
		if n%4 != 0 {
			// enough on the stack to get somewhere
			for range 4 {
				args = append(args, "0", strconv.Itoa(r.Intn(4)))
			}
		}
		for range length {
			v := r.Intn(4)
			if r.Intn(3) == 0 {
				v = r.Intn(length+8) - 1
			}
			args = append(args, strconv.Itoa(r.Intn(10)), strconv.Itoa(v))
		}
		want, ok1 := runCounted(plain, args)
		got, ok2 := runCounted(fast, args)
		if ok1 && ok2 && want != got {
			t.Fatalf("args %v:\nwithout the optimiser: %s\nwith it: %s", args, want, got)
		}
		if len(want) > 13 && want[:13] == "exit status 0" {
			clean++
		}
	}
	t.Logf("%d calls, %d without a panic", calls, clean)
}
