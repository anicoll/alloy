package main

import "fmt"

func fannkuch(n int) (int, int) {
	var perm [16]int
	var perm1 [16]int
	var count [16]int
	maxFlips := 0
	checksum := 0
	permCount := 0
	r := n
	for i := 0; i < n; i++ {
		perm1[i] = i
	}
	for {
		for ; r != 1; r-- {
			count[r-1] = r
		}
		for i := 0; i < n; i++ {
			perm[i] = perm1[i]
		}
		flips := 0
		for k := perm[0]; k != 0; k = perm[0] {
			i := 0
			j := k
			for i < j {
				t := perm[i]
				perm[i] = perm[j]
				perm[j] = t
				i++
				j--
			}
			flips++
		}
		if flips > maxFlips {
			maxFlips = flips
		}
		if permCount%2 == 0 {
			checksum += flips
		} else {
			checksum -= flips
		}
		for {
			if r == n {
				return checksum, maxFlips
			}
			p0 := perm1[0]
			for i := 0; i < r; i++ {
				perm1[i] = perm1[i+1]
			}
			perm1[r] = p0
			count[r]--
			if count[r] > 0 {
				break
			}
			r++
		}
		permCount++
	}
}

func main() {
	sum, flips := fannkuch(11)
	fmt.Printf("%d\n%d\n", sum, flips)
}
