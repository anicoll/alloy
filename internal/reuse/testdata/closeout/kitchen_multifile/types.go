package main

type Record struct {
	ID   int
	Name string
	Data []byte
}

type Cache struct{ slots [4][]byte }

//go:noinline
func consume(b []byte) int {
	t := 0
	for _, c := range b {
		t += int(c)
	}
	return t
}

//go:noinline
func decode(r *Record, in string) {
	r.ID = len(in)
	r.Name = in
	r.Data = nil
}

//go:noinline
func use(r *Record) int { return r.ID + len(r.Name) + len(r.Data) }
