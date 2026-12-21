package index

import (
	"errors"
	"strings"
)

// Clause is one part of a query: a term or a phrase, possibly negated.
type Clause struct {
	Terms   []string
	Negated bool
}

// Query is a parsed query.
//
// The grammar is deliberately small: space-separated clauses are ANDed, the
// word OR anywhere switches the whole query to OR, a leading minus negates a
// clause, and double quotes make a phrase. No parentheses: mixing AND and OR at
// the same level is ambiguous to a reader, and a query language that is
// ambiguous to a reader is a query language that returns surprises.
type Query struct {
	Clauses []Clause
	Or      bool
	Raw     string
}

// Parse turns query text into a Query.
func Parse(text string) (*Query, error) {
	q := &Query{Raw: text}
	runes := []rune(text)
	i := 0
	for i < len(runes) {
		for i < len(runes) && isSpace(runes[i]) {
			i++
		}
		if i >= len(runes) {
			break
		}

		negated := false
		if runes[i] == '-' && i+1 < len(runes) && !isSpace(runes[i+1]) {
			negated = true
			i++
		}

		if runes[i] == '"' {
			i++
			start := i
			for i < len(runes) && runes[i] != '"' {
				i++
			}
			if i >= len(runes) {
				return nil, errors.New("unterminated quote in query")
			}
			phrase := string(runes[start:i])
			i++
			terms := tokenizePhraseAll(phrase)
			if len(terms) == 0 {
				return nil, errors.New("empty phrase in query")
			}
			q.Clauses = append(q.Clauses, Clause{Terms: terms, Negated: negated})
			continue
		}

		start := i
		for i < len(runes) && !isSpace(runes[i]) {
			i++
		}
		word := string(runes[start:i])
		if strings.EqualFold(word, "or") {
			q.Or = true
			continue
		}
		terms := tokenizePhrase(word)
		if len(terms) == 0 {
			// A word made only of stop words: ignore it rather than fail, but if
			// the whole query is like that, the caller gets an error below.
			continue
		}
		q.Clauses = append(q.Clauses, Clause{Terms: terms, Negated: negated})
	}

	if len(q.Clauses) == 0 {
		return nil, errors.New("query has no searchable terms")
	}
	positive := false
	for _, c := range q.Clauses {
		if !c.Negated {
			positive = true
			break
		}
	}
	if !positive {
		return nil, errors.New("query needs at least one term that is not negated")
	}
	return q, nil
}

// String rebuilds a readable form, which the HTTP API echoes back.
func (q *Query) String() string {
	parts := make([]string, 0, len(q.Clauses))
	for _, c := range q.Clauses {
		prefix := ""
		if c.Negated {
			prefix = "-"
		}
		if len(c.Terms) > 1 {
			parts = append(parts, prefix+`"`+strings.Join(c.Terms, " ")+`"`)
		} else {
			parts = append(parts, prefix+c.Terms[0])
		}
	}
	joiner := " "
	if q.Or {
		joiner = " OR "
	}
	return strings.Join(parts, joiner)
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}
