package main

import "fmt"

func table(n, m int) [][]int {
	t := make([][]int, n)
	for i := range t {
		t[i] = make([]int, m)
	}
	return t
}

func distance(a, b string) int {
	d := table(len(a)+1, len(b)+1)
	for i := range d {
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
		}
	}
	return d[len(a)][len(b)]
}

func common(a, b string) int {
	t := table(len(a)+1, len(b)+1)
	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			if a[i] == b[j] {
				t[i+1][j+1] = t[i][j] + 1
			} else {
				t[i+1][j+1] = max(t[i][j+1], t[i+1][j])
			}
		}
	}
	return t[len(a)][len(b)]
}

func knapsack(weights, values []int, room int) int {
	best := table(len(weights)+1, room+1)
	for i := 1; i <= len(weights); i++ {
		for w := 0; w <= room; w++ {
			best[i][w] = best[i-1][w]
			if weights[i-1] <= w {
				best[i][w] = max(best[i][w], best[i-1][w-weights[i-1]]+values[i-1])
			}
		}
	}
	return best[len(weights)][room]
}

func text(n, x int) string {
	s := []byte{}
	for i := 0; i < n; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		s = append(s, byte('a'+(x>>12)%6))
	}
	return string(s)
}

func main() {
	a, b := text(3000, 1), text(3000, 2)
	total := 0
	for r := 0; r < 4; r++ {
		total += distance(a[r:], b)*100000 + common(a, b[r:])
	}
	weights, values := []int{}, []int{}
	x := 3
	for i := 0; i < 300; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		weights = append(weights, 5+(x>>8)%60)
		values = append(values, 10+(x>>16)%90)
	}
	fmt.Println(total, knapsack(weights, values, 20000))
}
