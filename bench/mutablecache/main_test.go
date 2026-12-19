package main

import "testing"

func TestModesEquivalent(t *testing.T) {
	const n = 5000 // wraps the 1024 slots several times
	stock := runStock(n)
	hand := runHandReuse(n)
	if stock != hand {
		t.Fatalf("outputs differ: stock=%d hand-reuse=%d", stock, hand)
	}
	if again := runHandReuse(n); again != stock {
		t.Fatalf("second hand-reuse run=%d, want %d", again, stock)
	}
}
