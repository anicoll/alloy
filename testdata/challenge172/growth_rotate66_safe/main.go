// growth_rotate66_safe: 66 holders rotate once per iteration.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(rows [][]string) {
	var h0, h1, h2, h3, h4, h5, h6, h7, h8, h9, h10, h11, h12, h13, h14, h15, h16, h17, h18, h19, h20, h21, h22, h23, h24, h25, h26, h27, h28, h29, h30, h31, h32, h33, h34, h35, h36, h37, h38, h39, h40, h41, h42, h43, h44, h45, h46, h47, h48, h49, h50, h51, h52, h53, h54, h55, h56, h57, h58, h59, h60, h61, h62, h63, h64, h65 string
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row[0]...)
		h65 = h64
		h64 = h63
		h63 = h62
		h62 = h61
		h61 = h60
		h60 = h59
		h59 = h58
		h58 = h57
		h57 = h56
		h56 = h55
		h55 = h54
		h54 = h53
		h53 = h52
		h52 = h51
		h51 = h50
		h50 = h49
		h49 = h48
		h48 = h47
		h47 = h46
		h46 = h45
		h45 = h44
		h44 = h43
		h43 = h42
		h42 = h41
		h41 = h40
		h40 = h39
		h39 = h38
		h38 = h37
		h37 = h36
		h36 = h35
		h35 = h34
		h34 = h33
		h33 = h32
		h32 = h31
		h31 = h30
		h30 = h29
		h29 = h28
		h28 = h27
		h27 = h26
		h26 = h25
		h25 = h24
		h24 = h23
		h23 = h22
		h22 = h21
		h21 = h20
		h20 = h19
		h19 = h18
		h18 = h17
		h17 = h16
		h16 = h15
		h15 = h14
		h14 = h13
		h13 = h12
		h12 = h11
		h11 = h10
		h10 = h9
		h9 = h8
		h8 = h7
		h7 = h6
		h6 = h5
		h5 = h4
		h4 = h3
		h3 = h2
		h2 = h1
		h1 = h0
		h0 = string(buf)
	}
	fmt.Println(string(h65))
}

func main() {
	run([][]string{{"word00"}, {"word01"}, {"word02"}, {"word03"}, {"word04"}, {"word05"}, {"word06"}, {"word07"}, {"word08"}, {"word09"}, {"word10"}, {"word11"}, {"word12"}, {"word13"}, {"word14"}, {"word15"}, {"word16"}, {"word17"}, {"word18"}, {"word19"}, {"word20"}, {"word21"}, {"word22"}, {"word23"}, {"word24"}, {"word25"}, {"word26"}, {"word27"}, {"word28"}, {"word29"}, {"word30"}, {"word31"}, {"word32"}, {"word33"}, {"word34"}, {"word35"}, {"word36"}, {"word37"}, {"word38"}, {"word39"}, {"word40"}, {"word41"}, {"word42"}, {"word43"}, {"word44"}, {"word45"}, {"word46"}, {"word47"}, {"word48"}, {"word49"}, {"word50"}, {"word51"}, {"word52"}, {"word53"}, {"word54"}, {"word55"}, {"word56"}, {"word57"}, {"word58"}, {"word59"}, {"word60"}, {"word61"}, {"word62"}, {"word63"}, {"word64"}, {"word65"}, {"word66"}, {"word67"}})
}
