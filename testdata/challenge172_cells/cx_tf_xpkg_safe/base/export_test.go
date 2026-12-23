package base

// Kept is the first buffer.
var Kept []byte

func (s Sink) Hold(v []byte) int {
	if Kept == nil {
		Kept = v
	}
	return s.Quiet.Put(v)
}
