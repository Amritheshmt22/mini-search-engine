// Package tokenize turns text into the terms an index stores.
//
// The output keeps positions because a phrase query ("data base" as opposed to
// "database") can only be answered if the index remembers where each term
// appeared, not just how often.
package tokenize

import (
	"strings"
	"unicode"
)

// stopWords are dropped from the index. They appear in almost every document,
// so they cost posting-list space and carry no signal. A real engine makes this
// configurable per language; this one ships a small English list.
var stopWords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "but": {},
	"by": {}, "for": {}, "if": {}, "in": {}, "into": {}, "is": {}, "it": {}, "no": {},
	"not": {}, "of": {}, "on": {}, "or": {}, "such": {}, "that": {}, "the": {},
	"their": {}, "then": {}, "there": {}, "these": {}, "they": {}, "this": {},
	"to": {}, "was": {}, "will": {}, "with": {},
}

// Token is one indexed term and where it sat in the document.
type Token struct {
	Term     string
	Position int
}

// IsStopWord reports whether a term is in the stop list.
func IsStopWord(term string) bool {
	_, ok := stopWords[term]
	return ok
}

// Tokens splits text into terms, lowercasing and dropping punctuation.
//
// Positions count every word, including stop words, so that "the quick brown
// fox" and "quick brown fox" give "quick" the same position it had in the
// sentence. Dropping stop words without keeping their slots would make phrases
// match across the gap they left.
func Tokens(text string) []Token {
	out := make([]Token, 0, 16)
	pos := 0
	i := 0
	runes := []rune(text)
	for i < len(runes) {
		// Skip anything that is not a letter or digit.
		for i < len(runes) && !isWordRune(runes[i]) {
			i++
		}
		start := i
		for i < len(runes) && isWordRune(runes[i]) {
			i++
		}
		if start == i {
			continue
		}
		term := strings.ToLower(string(runes[start:i]))
		if !IsStopWord(term) {
			out = append(out, Token{Term: term, Position: pos})
		}
		pos++
	}
	return out
}

// All is Tokens without the stop-word filter: every word, with its position.
//
// Phrase queries need this. "state of the art" is a phrase of four words, and
// if the index drops "of" and "the" the phrase becomes "state art", which is a
// different phrase that matches different documents. A single-term query is the
// opposite case: searching for "the" is meaningless, so stop words are dropped
// there.
func All(text string) []Token {
	out := make([]Token, 0, 16)
	pos := 0
	i := 0
	runes := []rune(text)
	for i < len(runes) {
		for i < len(runes) && !isWordRune(runes[i]) {
			i++
		}
		start := i
		for i < len(runes) && isWordRune(runes[i]) {
			i++
		}
		if start == i {
			continue
		}
		out = append(out, Token{Term: strings.ToLower(string(runes[start:i])), Position: pos})
		pos++
	}
	return out
}

// Terms is Tokens without the positions, for callers that only need the words.
func Terms(text string) []string {
	toks := Tokens(text)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Term
	}
	return out
}

// isWordRune decides what belongs to a word. Marks are included on purpose:
// Devanagari and many other scripts write vowels as combining marks, so a
// letter-only rule splits "नमस्ते" into fragments. A real engine uses the full
// Unicode word-break tables; this covers the common case correctly.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}
