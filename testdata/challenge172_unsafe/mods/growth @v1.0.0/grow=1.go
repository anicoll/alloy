package main

func equals(rows []string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		buf = append(buf, '!')
		if kept == nil {
			kept = buf
		}
		total = total*3 + tally(buf)
	}
	return total
}
