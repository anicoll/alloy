package main

import "fmt"

var sinkGlobal []byte

// sum reads the buffer and retains nothing.
func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// remember retains its argument.
func remember(b []byte) { sinkGlobal = b }

func produce(b []byte) byte { return byte(len(b)) }

// inPlaceKnown: length 0, capacity 8, two elements: never reallocates.
func inPlaceKnown() int {
	s := make([]byte, 0, 8)
	s = append(s, 1, 2)
	return sum(s)
}

// firstFromNil: appending to a nil slice always allocates.
func firstFromNil() int {
	var s []byte
	s = append(s, 1)
	return sum(s)
}

// growBeyondCap: three elements into capacity two always reallocates.
func growBeyondCap() int {
	s := make([]byte, 0, 2)
	s = append(s, 1, 2, 3)
	return sum(s)
}

// unknownLen: the length depends on the input, so growth is a possibility.
func unknownLen(n int) int {
	s := make([]byte, n)
	s = append(s, 1)
	return sum(s)
}

// loopAccumulate: positive candidate. The accumulator is consumed only by a
// non-retaining call; the previous generation is dead at every iteration.
func loopAccumulate(items [][]byte) int {
	var result []byte
	for _, item := range items {
		result = append(result, item...)
	}
	return sum(result)
}

// resultReturned: the grown slice leaves the function.
func resultReturned(items [][]byte) []byte {
	var result []byte
	for _, item := range items {
		result = append(result, item...)
	}
	return result
}

// retainedAlias: a header for the original storage is used after the
// append, so the previous generation may survive.
func retainedAlias(data []byte) int {
	original := data[:10]
	data = append(data, 1, 2, 3)
	return sum(original) + sum(data)
}

// escapedPrevious: the old storage is published before it is grown.
func escapedPrevious() int {
	s := make([]byte, 0, 4)
	remember(s)
	s = append(s, 1, 2, 3, 4, 5)
	return sum(s)
}

// capObserved: capacity is part of the observable behaviour.
func capObserved() int {
	var s []byte
	s = append(s, 1)
	return cap(s)
}

// selfAppend: source and destination are the same storage.
func selfAppend(n int) int {
	data := make([]byte, n)
	data = append(data, data...)
	return sum(data)
}

// shiftAppend: source overlaps the destination within one array.
func shiftAppend(n int) int {
	data := make([]byte, n)
	data = append(data[:0], data[2:]...)
	return sum(data)
}

// clipped: a full slice expression restricts capacity; the original header
// keeps the previous generation alive.
func clipped(n int) int {
	data := make([]byte, n)
	limited := data[:len(data):len(data)]
	limited = append(limited, 1)
	return sum(limited) + sum(data)
}

// argEvaluatedFirst: the argument reads the old header before the append.
func argEvaluatedFirst(n int) int {
	data := make([]byte, n)
	data = append(data, produce(data))
	return sum(data)
}

// borrowed: the storage belongs to the caller.
func borrowed(p []byte) int {
	p = append(p, 1)
	return sum(p)
}

// captured: the slice is shared with a closure.
func captured() int {
	var s []byte
	add := func() { s = append(s, 1) }
	add()
	add()
	return sum(s)
}

// loopRetained: each iteration keeps a header for the previous storage.
func loopRetained(n int) int {
	cur := make([]byte, 1)
	t := 0
	for i := 0; i < n; i++ {
		old := cur
		cur = append(cur, byte(i))
		t += int(old[0])
	}
	return t + sum(cur)
}

// stringified: string(b) copies, so converting does not keep the storage.
func stringified(items [][]byte) int {
	var r []byte
	for _, item := range items {
		r = append(r, item...)
	}
	return len(string(r))
}

func main() {
	fmt.Println(inPlaceKnown(), firstFromNil(), growBeyondCap(), unknownLen(3),
		loopAccumulate([][]byte{{1}, {2}}), len(resultReturned(nil)),
		retainedAlias(make([]byte, 12)), escapedPrevious(), capObserved(),
		selfAppend(3), shiftAppend(4), clipped(2), argEvaluatedFirst(2),
		borrowed(nil), captured(), loopRetained(3), stringified(nil))
}
