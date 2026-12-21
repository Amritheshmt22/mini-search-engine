# mini-search-engine

A full-text search engine written from scratch in Go: an inverted index with
positions, BM25 ranking, phrase queries, boolean operators, an HTTP API and
snapshot persistence. 32 tests, standard library only.

Search is the other half of retrieval: a vector index answers "what is near this
embedding", and an inverted index answers "which documents contain these words,
and which of them is actually about it". This is the second kind, built the way
a real engine builds it.

## Benchmark, first

20,000 synthetic documents of 60 words from a 5,000-word Zipf-distributed
vocabulary, 500 queries per shape, k=10:

```
index build:   355ms (56315 docs/sec)
documents:     20000
distinct terms: 5000
postings:      922484
avg doc len:   60.0 words
snapshot size: 13.4 MB (701.4 bytes per document)

query shape              p50       p95       p99      hits
one common term      2.616ms   6.315ms  12.324ms        10
one rare term            5µs       8µs      19µs        10
two terms (AND)        821µs   1.922ms   4.318ms         9
phrase of two        4.651ms  21.318ms  28.776ms         5
OR of two            2.657ms   6.733ms  13.891ms        10
```

The gap between "one rare term" at 5µs and "one common term" at 2.6ms is the
whole cost model of a search engine: the work is the length of the posting list,
not the size of the index. A term in every document is a term that has to be
scored against every document.

## Real session

```
$ ./search serve -addr 127.0.0.1:8080

$ curl -s -X POST localhost:8080/documents -d '{"text":"the quick brown fox jumps over the lazy dog"}'
{"documents":1,"id":1}

$ curl -s -X POST localhost:8080/documents/batch -d '{"documents":[
    {"text":"redis is an in memory data store used as a cache"},
    {"text":"postgres is a relational database with a write ahead log"},
    {"text":"a search engine keeps an inverted index from terms to documents"},
    {"text":"the quick fox runs faster than the slow dog"}]}'
{"added":4,"documents":5}

$ curl -s "localhost:8080/search?q=fox&k=3"
{"count":2,"query":"fox","results":[
  {"id":1,"score":0.9128,"text":"the quick brown fox jumps over the lazy dog"},
  {"id":5,"score":0.9128,"text":"the quick fox runs faster than the slow dog"}],
 "took_micro":22}

$ curl -s 'localhost:8080/search?q=%22quick%20brown%22&k=3'
{"count":1,"query":"\"quick brown\"","results":[
  {"id":1,"score":1.4454,"text":"the quick brown fox jumps over the lazy dog"}],
 "took_micro":19}

$ curl -s "localhost:8080/search?q=database%20OR%20cache&k=3"
{"count":2,"query":"database OR cache","results":[
  {"id":3,"score":1.3863,"text":"postgres is a relational database with a write ahead log"},
  {"id":2,"score":1.3318,"text":"redis is an in memory data store used as a cache"}],
 "took_micro":15}

$ curl -s "localhost:8080/search?q=fox%20-dog&k=3"
{"count":0,"query":"fox -dog","results":null,"took_micro":10}
```

Note the phrase query: both documents contain "quick" and "brown", but only one
contains them next to each other. And `fox -dog` returns nothing, because every
document with "fox" also has "dog".

```
$ curl -s localhost:8080/stats
{"documents":5,"terms":39,"postings":47,"avg_doc_len":10,"total_words":50}

$ curl -s -X POST localhost:8080/admin/snapshot
{"bytes":1311,"documents":5,"path":"/tmp/se.gob"}

# restart with -data /tmp/se.gob
2026/12/21 08:29:32 loaded 5 documents from /tmp/se.gob
```

## What it does

- **Inverted index with positions**: `term -> [(docID, [positions])]`, so a
  phrase query can check adjacency and not just co-occurrence.
- **BM25 ranking**: term frequency with saturation, inverse document frequency,
  and document-length normalisation.
- **Query language**: space-separated terms are AND, `OR` switches to union,
  `-term` excludes, `"a phrase"` requires adjacency.
- **HTTP API**: add one document, add a batch, fetch a document, search, stats,
  snapshot.
- **Persistence**: gob snapshot written to a temp file and renamed, loaded on
  start.
- **Benchmark subcommand**: builds a Zipf-distributed corpus and reports p50,
  p95 and p99 per query shape, plus index size.

## How it works

### The index is the data structure

```
"fox"    -> [ (1, [3]), (5, [2]) ]
"quick"  -> [ (1, [1]), (5, [1]) ]
"brown"  -> [ (1, [2]) ]
```

A search never reads a document. It looks up the query's terms, walks their
posting lists, and ranks what it finds. Positions are stored because
"quick brown" as a phrase is a different query from "quick" and "brown"
anywhere: the phrase needs the two positions to differ by exactly one.

### BM25 in one paragraph

A term that appears three times in a document matters more than a term that
appears once, but not three times more: the `K1` factor saturates the term
frequency. A long document should not win just because it has more room for any
word, so `B` divides the term frequency by the document length relative to the
average. And a term that appears in every document tells you nothing, so the
inverse document frequency part drives its weight toward zero. That is the whole
formula, and it is why a document with one rare word beats a document with the
common word everyone uses.

### Stop words are dropped from queries, not from the index

The first version dropped stop words at index time, which is the textbook
suggestion: they are in every document and they waste posting space. It also
made phrase queries impossible. "state of the art" became the two-term phrase
"state art", which matches the wrong documents, and a document that actually
says "state of the art" has "state" at position 1 and "art" at position 4, so it
fails the adjacency check.

The fix is to index every word and drop stop words only from single-term
queries, where they are genuinely useless. The cost is a bigger index; the gain
is that phrases mean what they say. There is a test for exactly this case.

### The quadratic bug the benchmark found

The first scoring loop asked, for each candidate document, "how often does this
document contain the term?" by scanning the term's posting list. For a term in
every document that is a scan of the whole list per document, so scoring was
quadratic: a common-term query took **17.6 ms** at p50 on 20,000 documents.

Scoring by walking each posting list once and accumulating into a score map is
linear in the total postings. The same query is now **2.6 ms** at p50, and the
shape of the benchmark table - rare terms in microseconds, common terms in
milliseconds - is the cost model made visible rather than hidden behind an
average.

### Why the snapshot is deterministic

The snapshot holds a sorted slice of terms, not a map. Go encodes maps in random
order, so two saves of the same index produced different bytes, which makes a
content hash useless and a persistence test meaningless. Sorting the terms fixed
both, and the test asserts two saves are byte-identical.

## Key files

| File | What is inside |
| --- | --- |
| `internal/tokenize/tokenize.go` | Tokenizer with positions; stop-word list; the "all words" variant phrases need. |
| `internal/index/index.go` | Posting lists, add/replace, BM25 scoring, snapshot save/load. |
| `internal/index/query.go` | Query parsing: terms, OR, `-negation`, quoted phrases. |
| `internal/index/phrase.go` | Phrase tokenisation, including stop words. |
| `internal/server/server.go` | HTTP handlers, JSON shapes, access log, snapshot endpoint. |
| `cmd/search/main.go` | `serve` with flags, signals and graceful shutdown. |
| `cmd/search/bench.go` | The benchmark above: Zipf corpus, latency percentiles, index size. |
| `internal/tokenize/tokenize_test.go` | 7 tests: casing, stop words, positions, unicode. |
| `internal/index/index_test.go` | 18 tests: ranking, AND/OR/negation, phrases, persistence, re-indexing. |
| `internal/server/server_test.go` | 7 tests: every endpoint, error codes, snapshot and reload. |

## How to run

Needs Go 1.22 or newer. No dependencies.

```bash
go test ./...
go test -race ./...
go build -o search ./cmd/search

./search bench -n 20000 -words 60 -queries 500
./search serve -addr 127.0.0.1:8080 -data ./index.gob
```

API:

```
POST /documents              {"id": optional, "text": "..."}
POST /documents/batch        {"documents": [{"text": "..."}, ...]}
GET  /documents/{id}
GET  /search?q=fox&k=10
GET  /stats
POST /admin/snapshot
GET  /healthz
```

Status codes: `201` created, `200` ok, `400` bad request or bad query, `404` no
such document.

## What I learned

- **The posting list is the cost.** Query time is proportional to how many
  postings the query touches, not to the number of documents. The benchmark
  makes that visible: 5µs for a rare term, 2.6ms for one in every document.
- **The naive scoring loop is quadratic and nobody notices at small scale.**
  Scanning a posting list per candidate document is fine on ten documents and
  unusable on twenty thousand. Walking each list once fixed it, and the
  benchmark is what made the difference visible.
- **Dropping stop words at index time breaks phrases.** It is the textbook
  advice and it is wrong for any engine that supports phrase search. Index
  everything; filter at query time, where stop words cost nothing.
- **Map iteration order leaks into file formats.** A gob-encoded map made two
  saves of the same index differ byte for byte. Sorting the terms fixed the
  determinism and made the persistence test able to compare files.
- **Positions are what make a phrase a phrase.** Without them an index can only
  say "contains both words", which is why naive engines return pages that
  mention the words in different paragraphs.
- **Unicode marks are part of a word.** A letter-only tokenizer splits "नमस्ते"
  into fragments because the vowels are combining marks. One test caught it.

## Limits and next steps

- No stemming or lemmatisation: "run" and "running" are different terms.
- No fuzzy matching, no wildcards, no synonyms.
- No parentheses or precedence: a query mixing AND and OR is either all-AND or
  all-OR, which is a deliberate simplification, not an oversight.
- Single process, no sharding, no replication, no incremental merge.
- The whole index is in memory; the snapshot is a full rewrite, not an
  incremental one.
- Snippets are not generated: results return the whole document text.
- Phrase matching walks position lists linearly; a skip-list or a positional
  intersection with galloping search would be the next optimisation.
- Next steps: stemming, incremental segments with background merging (the Lucene
  model), BM25F for multiple fields, and query expansion.

## AI assistance

Built with an AI pair programmer (Instinct) writing code, tests, the benchmark
and this README alongside me. The design decisions (positions in postings, stop
words at query time only, deterministic snapshots, scoring from posting lists),
both bugs above, and running the benchmark and the live session were done in the
same session. Treat it as AI-assisted work, not purely hand-written code.
