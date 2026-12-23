// cx_tf_middepth_retain: run calls quiet.put through three embeddings; the test file
// declares put on the type in the middle, and that one keeps the records.
package lib

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

// load fills every record; only the first round links kids.
func load(items []rec, round int) {
	for j := range items {
		items[j].n = 10*round + j + 1
		if round == 0 {
			items[j].kid = shared
		}
	}
}

func tally(items []rec) int {
	t := 0
	for j := range items {
		t += items[j].n
		if items[j].kid != nil {
			t += 1000 * items[j].kid.n
		}
	}
	return t
}

type quiet struct{}

func (quiet) put(v []rec) int { return tally(v) }

type inner struct{ quiet }

type middle struct{ inner }

type outer struct{ *middle }

func run(sizes []int) int {
	total := 0
	o := outer{&middle{}}
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		total += o.put(items)
	}
	return total
}
