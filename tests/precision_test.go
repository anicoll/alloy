package tests

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Floats with a given precision, to and well past the digits that a float has,
// through fmt and strconv against Go's.
func TestFloatPrecisionAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() Result[void] {
	data := os.ReadFile(os.Args[1])?
	for _, line := range strings.Split(string(data), "\n") {
		fs := strings.Fields(line)
		if len(fs) != 2 {
			continue
		}
		v := strconv.ParseFloat(fs[0], 64)?
		p := strconv.Atoi(fs[1])?
		fmt.Printf("%.*f|%.*e|%.*g\n", p, v, p, v, p, v)
		fmt.Printf("%+030.*f|%-30.*e|% .*g\n", p, v, p, v, p, v)
		fmt.Println(strconv.FormatFloat(v, 'f', p, 64), strconv.FormatFloat(v, 'e', p, 32), strconv.FormatFloat(v, 'g', p, 64))
		xs := []float64{v, -v}
		for _, x := range xs {
			fmt.Print(fmt.Sprintf("%.120f %.101e ", x, x))
		}
		fmt.Println()
	}
	return Ok()
}
`)
	rng := rand.New(rand.NewSource(1))
	var data, want strings.Builder
	specials := []float64{0, 0.1, 1e21, 1e-7, math.MaxFloat64, -math.MaxFloat64, math.SmallestNonzeroFloat64, 0x1.fffffffffffffp-1022, math.MaxFloat32, math.Inf(1), math.Inf(-1), math.NaN()}
	sizes := []int{8, 30, 99, 102, 420, 850, 1200}
	for i := range 1500 {
		var v float64
		switch {
		case i < len(specials)*len(sizes):
			v = specials[i%len(specials)]
		case i%3 == 0:
			v = math.Float64frombits(rng.Uint64())
		case i%3 == 1:
			v = math.Float64frombits(rng.Uint64() >> 12) // subnormal
		default:
			v = rng.NormFloat64() * math.Pow(10, float64(rng.Intn(60)-30))
		}
		p := rng.Intn(sizes[rng.Intn(len(sizes))])
		if i%50 == 0 {
			p = []int{100, 101, 191, 192, 767, 1074, 1075}[i/50%7]
		}
		if i%500 == 7 {
			p = 100000
		}
		fmt.Fprintln(&data, strconv.FormatFloat(v, 'g', -1, 64), p)
		fmt.Fprintf(&want, "%.*f|%.*e|%.*g\n", p, v, p, v, p, v)
		fmt.Fprintf(&want, "%+030.*f|%-30.*e|% .*g\n", p, v, p, v, p, v)
		fmt.Fprintln(&want, strconv.FormatFloat(v, 'f', p, 64), strconv.FormatFloat(v, 'e', p, 32), strconv.FormatFloat(v, 'g', p, 64))
		fmt.Fprintf(&want, "%.120f %.101e %.120f %.101e \n", v, v, -v, -v)
	}
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, []byte(data.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, code := command(".", "", 2*time.Minute, bin, file)
	if code != 0 || out != want.String() {
		got, exp := strings.Split(out, "\n"), strings.Split(want.String(), "\n")
		i := 0
		for i < len(got)-1 && got[i] == exp[i] {
			i++
		}
		t.Errorf("code %d, line %d is %.2000q, want %.2000q\n%s", code, i, got[i], exp[i], errs)
	}
}
