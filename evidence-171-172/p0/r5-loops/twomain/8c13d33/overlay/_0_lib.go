package lib

type Log[T string | []byte] struct{ Lines []T }

func (l *Log[T]) Run(n int) {
	var alloyReuseStorage []byte
	for i := 0; i < n; i++ {
		alloyReuseN := n
		var b []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain_0 {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			b = alloyReuseStorage[:alloyReuseN:alloyReuseN]
			for alloyReuseI := range b {
				b[alloyReuseI] = 0
			}
		} else {
			b = make([]byte, alloyReuseN)
		}
		b[0] = byte('a' + i)
		l.Lines = append(l.Lines, T(b))
	}
}

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
