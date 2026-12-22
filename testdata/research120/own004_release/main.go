// Command own004_release: the spawned owner publishes the buffer's address as
// a map key, then the parent reads through it (OWN-004).
package main

var seen = map[*byte]bool{}

func consume(b []byte, done chan bool) {
	b[1] = 1
	seen[&b[0]] = true
	done <- true
}

func main() {
	done := make(chan bool)
	b := make([]byte, 16)
	b[0] = 'a'
	go consume(b, done)
	<-done
	for p := range seen {
		println(*p)
	}
}
