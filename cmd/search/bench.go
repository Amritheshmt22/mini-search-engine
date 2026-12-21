package main

import (
	"bytes"
	"flag"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/Amritheshmt22/mini-search-engine/internal/index"
)

// runBench measures the two things that decide whether an index is usable:
// how long a query takes, and how big the index is for the documents it holds.
func runBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	n := fs.Int("n", 20000, "number of documents to index")
	words := fs.Int("words", 60, "words per document")
	vocab := fs.Int("vocab", 5000, "vocabulary size")
	queries := fs.Int("queries", 500, "number of queries to run")
	k := fs.Int("k", 10, "results per query")
	if err := fs.Parse(args); err != nil {
		return err
	}

	docs, vocabulary := makeCorpus(*n, *words, *vocab, 11)

	fmt.Printf("documents=%d words/doc=%d vocab=%d queries=%d k=%d\n\n", *n, *words, *vocab, *queries, *k)

	ix := index.New()
	buildStart := time.Now()
	for _, d := range docs {
		ix.Add(d)
	}
	build := time.Since(buildStart)

	var buf bytes.Buffer
	if err := ix.Save(&buf); err != nil {
		return err
	}
	st := ix.Stats()

	fmt.Printf("index build:   %s (%.0f docs/sec)\n", build.Round(time.Millisecond),
		float64(*n)/build.Seconds())
	fmt.Printf("documents:     %d\n", st.Documents)
	fmt.Printf("distinct terms: %d\n", st.Terms)
	fmt.Printf("postings:      %d\n", st.Postings)
	fmt.Printf("avg doc len:   %.1f words\n", st.AvgDocLen)
	fmt.Printf("snapshot size: %.1f MB (%.1f bytes per document)\n",
		float64(buf.Len())/(1<<20), float64(buf.Len())/float64(st.Documents))

	// Query mix: single common terms, single rare terms, AND of two terms,
	// phrases, and OR. Different shapes cost very different amounts, and one
	// average over all of them would hide that.
	common := vocabulary[:20]
	rare := vocabulary[len(vocabulary)-200:]
	rng := rand.New(rand.NewSource(7))
	type qcase struct {
		name  string
		build func() string
	}
	cases := []qcase{
		{"one common term", func() string { return common[rng.Intn(len(common))] }},
		{"one rare term", func() string { return rare[rng.Intn(len(rare))] }},
		{"two terms (AND)", func() string {
			return common[rng.Intn(len(common))] + " " + vocabulary[rng.Intn(len(vocabulary))]
		}},
		{"phrase of two", func() string {
			// Take two whole words from a real document, so the phrase actually
			// exists somewhere. A character-slice would cut mid-word and measure
			// the cost of a query that can never match.
			fields := strings.Fields(docs[rng.Intn(len(docs))])
			return `"` + fields[0] + " " + fields[1] + `"`
		}},
		{"OR of two", func() string {
			return common[rng.Intn(len(common))] + " OR " + rare[rng.Intn(len(rare))]
		}},
	}

	fmt.Printf("\n%-18s %9s %9s %9s %9s\n", "query shape", "p50", "p95", "p99", "hits")
	for _, c := range cases {
		lat := make([]time.Duration, 0, *queries)
		hits := 0
		for i := 0; i < *queries; i++ {
			q := c.build()
			start := time.Now()
			res, err := ix.Search(q, *k)
			lat = append(lat, time.Since(start))
			if err != nil {
				return fmt.Errorf("query %q: %w", q, err)
			}
			hits += len(res)
		}
		sort.Slice(lat, func(a, b int) bool { return lat[a] < lat[b] })
		fmt.Printf("%-18s %9s %9s %9s %9d\n", c.name,
			pct(lat, 50).Round(time.Microsecond), pct(lat, 95).Round(time.Microsecond),
			pct(lat, 99).Round(time.Microsecond), hits/(*queries))
	}

	fmt.Println("\np50/p95/p99 are per-query wall time; hits is the mean number of results returned.")
	return nil
}

func pct(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := len(sorted) * p / 100
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// makeCorpus builds documents from a vocabulary where common words appear far
// more often than rare ones, which is what real text looks like and what makes
// idf meaningful. Uniform random words would make every term equally useful.
func makeCorpus(n, words, vocabSize int, seed int64) ([]string, []string) {
	rng := rand.New(rand.NewSource(seed))
	vocabulary := make([]string, vocabSize)
	for i := range vocabulary {
		vocabulary[i] = wordFor(i)
	}
	// Zipf-ish: word i appears with weight 1/(i+1), so the first few words
	// dominate and the tail is rare.
	weights := make([]float64, vocabSize)
	total := 0.0
	for i := range weights {
		weights[i] = 1.0 / float64(i+1)
		total += weights[i]
	}
	cumulative := make([]float64, vocabSize)
	acc := 0.0
	for i, w := range weights {
		acc += w / total
		cumulative[i] = acc
	}

	pick := func() string {
		r := rng.Float64()
		lo, hi := 0, len(cumulative)-1
		for lo < hi {
			mid := (lo + hi) / 2
			if cumulative[mid] < r {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return vocabulary[lo]
	}

	docs := make([]string, n)
	buf := make([]byte, 0, words*10)
	for i := range docs {
		buf = buf[:0]
		for w := 0; w < words; w++ {
			if w > 0 {
				buf = append(buf, ' ')
			}
			buf = append(buf, pick()...)
		}
		docs[i] = string(buf)
	}
	return docs, vocabulary
}

// wordFor makes a stable pseudo-word from an index, so runs are comparable.
func wordFor(i int) string {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	b := make([]byte, 0, 8)
	x := i + 1
	for len(b) < 3+((i/26)%5) {
		b = append(b, letters[x%26])
		x = x/26 + 7
	}
	return string(b)
}
