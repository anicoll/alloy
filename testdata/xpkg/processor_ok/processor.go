package processor

// Consume reads its argument and keeps nothing.
func Consume(data []byte) int { return int(data[0]) }

// Sink is an open interface: its implementations are unknown.
type Sink interface{ Write([]byte) int }

// Emit hands its argument to an unknown implementation.
func Emit(w Sink, b []byte) int { return w.Write(b) }
