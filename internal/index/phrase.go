package index

import "github.com/Amritheshmt22/mini-search-engine/internal/tokenize"

// tokenizePhrase splits a single query word into index terms, dropping stop
// words: searching for "the" on its own is not a search.
//
// It uses the same tokenizer as indexing on purpose: a query term lowercased
// differently from the document would never match, and that bug is invisible
// until someone searches for "Redis" and gets nothing.
func tokenizePhrase(text string) []string {
	return tokenize.Terms(text)
}

// tokenizePhraseAll splits a quoted phrase into terms *including* stop words,
// because a phrase is a sequence and dropping words from the middle changes
// which documents it matches.
func tokenizePhraseAll(text string) []string {
	toks := tokenize.All(text)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Term
	}
	return out
}
