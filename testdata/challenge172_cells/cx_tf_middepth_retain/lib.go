// cx_tf_middepth_retain: run calls quiet.put through three embeddings; the test file
// declares put on the type in the middle, and that one keeps the record.
package lib

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

func tally(r *rec) int {
	if r == nil {
		return 0
	}
	if r.kid != nil {
		return r.n + 1000*r.kid.n
	}
	return r.n
}

type quiet struct{}

func (quiet) put(v *rec) int { return tally(v) }

type inner struct{ quiet }

type middle struct{ inner }

type outer struct{ *middle }

func run(sizes []int) int {
	total := 0
	o := outer{&middle{}}
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		total += o.put(r)
	}
	return total
}
