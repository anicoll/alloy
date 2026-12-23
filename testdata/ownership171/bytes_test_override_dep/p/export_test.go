package p

var First []byte

func (m *Meter) Take(p []byte) {
	if m.base.Take(p); First == nil {
		First = p
	}
}
