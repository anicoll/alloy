package main

import "testing"

func TestModesEquivalent(t *testing.T) {
	input := buildInput(9)
	stock := runStock(25, input)
	hand := runHandReuse(25, input)
	if stock != hand {
		t.Fatalf("outputs differ: stock=%d hand-reuse=%d", stock, hand)
	}
	// A second hand-reuse run exercises buffers/documents retained
	// from the first run inside runHandReuse's own scratch values.
	if again := runHandReuse(25, input); again != stock {
		t.Fatalf("second hand-reuse run=%d, want %d", again, stock)
	}
}
