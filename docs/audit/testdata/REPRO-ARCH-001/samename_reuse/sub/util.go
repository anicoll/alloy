package sub

var kept [][]byte


func Run(n int) int {
	for i := 0; i < n; i++ {
		b := make([]byte, 4)
		b[0] = byte(i + 1)
		kept = append(kept, b)
	}
	return int(kept[0][0] + kept[1][0] + kept[2][0])
}
