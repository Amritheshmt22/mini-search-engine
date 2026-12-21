package index

import (
	"bytes"
	"strings"
	"testing"
)

func build(t *testing.T, docs ...string) *Index {
	t.Helper()
	ix := New()
	for _, d := range docs {
		ix.Add(d)
	}
	return ix
}

func TestAddAndCount(t *testing.T) {
	ix := build(t, "the quick brown fox", "a lazy dog")
	if ix.Len() != 2 {
		t.Fatalf("len = %d, want 2", ix.Len())
	}
	st := ix.Stats()
	if st.Documents != 2 || st.Terms == 0 || st.Postings == 0 {
		t.Fatalf("stats = %+v", st)
	}
	if st.AvgDocLen <= 0 {
		t.Fatalf("avg doc len = %v", st.AvgDocLen)
	}
}

func TestSearchFindsTheRightDocument(t *testing.T) {
	ix := build(t,
		"the quick brown fox jumps over the lazy dog",
		"a slow green turtle walks along the river",
		"redis is an in memory data store",
	)
	got, err := ix.Search("turtle", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("got %+v, want doc 2", got)
	}
}

func TestSearchIsCaseInsensitive(t *testing.T) {
	ix := build(t, "Redis is a data store")
	for _, q := range []string{"redis", "REDIS", "Redis"} {
		got, err := ix.Search(q, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 {
			t.Fatalf("query %q returned %d results", q, len(got))
		}
	}
}

func TestMoreOccurrencesScoreHigher(t *testing.T) {
	ix := build(t,
		"database database database tuning",
		"database tuning for small machines",
	)
	got, err := ix.Search("database", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d results", len(got))
	}
	if got[0].ID != 1 {
		t.Fatalf("doc with three occurrences ranked second: %+v", got)
	}
}

func TestRareTermScoresHigherThanCommonTerm(t *testing.T) {
	// "system" is in every document, "quorum" in one. The rare term must carry
	// more weight, which is what the idf part of BM25 does.
	ix := build(t,
		"system design notes about quorum",
		"system design notes about caching",
		"system design notes about queues",
		"system design notes about logging",
	)
	// OR, because AND would only return the one document with both terms and
	// there would be no ranking to compare.
	got, err := ix.Search("system OR quorum", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("OR returned %d results, want 4", len(got))
	}
	if got[0].ID != 1 {
		t.Fatalf("expected the quorum document first, got %+v", got)
	}
	if got[0].Score <= got[1].Score {
		t.Fatalf("scores not ordered: %v then %v", got[0].Score, got[1].Score)
	}
}

func TestAndSemantics(t *testing.T) {
	ix := build(t,
		"alpha beta",
		"alpha gamma",
		"beta gamma",
	)
	got, err := ix.Search("alpha beta", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("AND returned %+v, want only doc 1", got)
	}
}

func TestOrSemantics(t *testing.T) {
	ix := build(t,
		"alpha beta",
		"alpha gamma",
		"beta gamma",
		"delta",
	)
	got, err := ix.Search("alpha OR gamma", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("OR returned %d results, want 3", len(got))
	}
	for _, r := range got {
		if r.ID == 4 {
			t.Fatal("OR returned a document with neither term")
		}
	}
}

func TestNegation(t *testing.T) {
	ix := build(t,
		"alpha beta",
		"alpha gamma",
		"alpha delta",
	)
	got, err := ix.Search("alpha -gamma", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2", len(got))
	}
	for _, r := range got {
		if r.ID == 2 {
			t.Fatal("negated term was not excluded")
		}
	}
}

func TestPhraseRequiresAdjacency(t *testing.T) {
	ix := build(t,
		"the quick brown fox",
		"the brown quick fox", // same words, different order
		"a quick brown thing", // the phrase, without the leading article
	)
	got, err := ix.Search(`"quick brown"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[uint64]bool{}
	for _, r := range got {
		ids[r.ID] = true
	}
	if !ids[1] || !ids[3] {
		t.Fatalf("phrase missed a document: %+v", ids)
	}
	if ids[2] {
		t.Fatal("phrase matched a document where the words are not adjacent")
	}
}

func TestPhraseWithAStopWordInside(t *testing.T) {
	// A phrase keeps its stop words, so "state of the art" is four terms and
	// matches only the document that actually says it. Dropping "of" and "the"
	// would turn the phrase into "state art", which matches the wrong document.
	ix := build(t,
		"a state of the art design",
		"a state art design",
	)
	got, err := ix.Search(`"state of the art"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("got %+v, want only doc 1", got)
	}
}

func TestMissingTermReturnsNothing(t *testing.T) {
	ix := build(t, "alpha beta")
	got, err := ix.Search("zzz", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestQueryErrors(t *testing.T) {
	ix := build(t, "alpha")
	for _, q := range []string{"", "   ", `"unterminated`, "the and of"} {
		if _, err := ix.Search(q, 5); err == nil {
			t.Fatalf("query %q should have failed", q)
		}
	}
	if _, err := ix.Search("-alpha", 5); err == nil {
		t.Fatal("a query with only a negated term should fail")
	}
}

func TestKLimitsResults(t *testing.T) {
	ix := New()
	for i := 0; i < 20; i++ {
		ix.Add("common word here")
	}
	got, err := ix.Search("common", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d results, want 5", len(got))
	}
}

func TestReindexingAnIDReplacesTheDocument(t *testing.T) {
	ix := New()
	if err := ix.AddWithID(7, "old text about turtles"); err != nil {
		t.Fatal(err)
	}
	if err := ix.AddWithID(7, "new text about rockets"); err != nil {
		t.Fatal(err)
	}
	if ix.Len() != 1 {
		t.Fatalf("len = %d, want 1", ix.Len())
	}
	if got, _ := ix.Search("turtles", 5); len(got) != 0 {
		t.Fatalf("the old text is still searchable: %+v", got)
	}
	if got, _ := ix.Search("rockets", 5); len(got) != 1 {
		t.Fatalf("the new text is not searchable: %+v", got)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	ix := build(t, "the quick brown fox", "redis and postgres", "a quick search engine")
	var buf bytes.Buffer
	if err := ix.Save(&buf); err != nil {
		t.Fatal(err)
	}

	restored := New()
	if err := restored.Load(bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	if restored.Len() != ix.Len() {
		t.Fatalf("len %d, want %d", restored.Len(), ix.Len())
	}
	for _, q := range []string{"quick", `"brown fox"`, "redis"} {
		a, err := ix.Search(q, 5)
		if err != nil {
			t.Fatal(err)
		}
		b, err := restored.Search(q, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(a) != len(b) {
			t.Fatalf("query %q: %d before, %d after", q, len(a), len(b))
		}
		for i := range a {
			if a[i].ID != b[i].ID || a[i].Score != b[i].Score {
				t.Fatalf("query %q result %d differs: %+v vs %+v", q, i, a[i], b[i])
			}
		}
	}
	// Saving twice must give identical bytes, which also proves ordering is stable.
	var buf2 bytes.Buffer
	if err := ix.Save(&buf2); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), buf2.Bytes()) {
		t.Fatal("two saves of the same index differ")
	}
}

func TestLoadRejectsGarbage(t *testing.T) {
	ix := New()
	if err := ix.Load(strings.NewReader("not a gob stream")); err == nil {
		t.Fatal("garbage loaded without error")
	}
}

func TestQueryStringRoundTrip(t *testing.T) {
	q, err := Parse(`quick "brown fox" -slow`)
	if err != nil {
		t.Fatal(err)
	}
	if got := q.String(); got != `quick "brown fox" -slow` {
		t.Fatalf("String() = %q", got)
	}
}
