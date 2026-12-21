package tokenize

import (
	"reflect"
	"testing"
)

func TestLowercasesAndSplits(t *testing.T) {
	got := Terms("The Quick, BROWN fox!")
	want := []string{"quick", "brown", "fox"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDropsStopWords(t *testing.T) {
	got := Terms("the cat and the hat")
	want := []string{"cat", "hat"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPositionsKeepStopWordSlots(t *testing.T) {
	// "quick" is the second word of the sentence, and must keep position 1 even
	// though "the" was dropped. Otherwise a phrase query could match across the
	// gap the stop word left.
	toks := Tokens("the quick brown fox")
	if toks[0].Term != "quick" || toks[0].Position != 1 {
		t.Fatalf("quick at %d, want position 1", toks[0].Position)
	}
	if toks[2].Term != "fox" || toks[2].Position != 3 {
		t.Fatalf("fox at %d, want position 3", toks[2].Position)
	}
}

func TestHandlesPunctuationAndDigits(t *testing.T) {
	got := Terms("version 2.0, released 2026-12-21")
	want := []string{"version", "2", "0", "released", "2026", "12", "21"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestUnicodeLetters(t *testing.T) {
	got := Terms("नमस्ते दुनिया")
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestEmptyInput(t *testing.T) {
	if got := Terms(""); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	if got := Terms("   !!! ???"); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
