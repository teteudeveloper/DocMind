package engine

import (
	"reflect"
	"testing"
)

// The cases below mirror the unit tests of crates/docmind-engine.

func TestNormalizeText(t *testing.T) {
	cases := []struct {
		in   string
		dehy bool
		want string
	}{
		{"  a  b \r\n\r\n\r\n c\t", true, "a b\n\nc"},
		{"infor-\nmação", true, "informação"},
		{"infor-\nmação", false, "infor-\nmação"},
		{"a\u00adb\u200bc\ufeff", true, "abc"},
		{"e\u0301", true, "é"}, // NFC
	}
	for _, c := range cases {
		if got := goNormalizeText(c.in, c.dehy); got != c.want {
			t.Errorf("normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTokenSpans(t *testing.T) {
	got := goTokenSpans("Olá, mundo!")
	want := []Span{{0, 3}, {3, 4}, {5, 10}, {10, 11}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(goTokenSpans("  \n ")) != 0 {
		t.Fatal("expected no tokens")
	}
}

func TestSplitText(t *testing.T) {
	got, _ := goSplitText("a b c", StrategyTokens, 10, 0)
	if !reflect.DeepEqual(got, []ChunkSpan{{0, 5, 3}}) {
		t.Fatalf("single chunk: %v", got)
	}
	got, _ = goSplitText("a b c.\n\nd e f g h", StrategyRecursive, 6, 0)
	if got[0] != (ChunkSpan{0, 6, 4}) {
		t.Fatalf("paragraph break: %v", got)
	}
	text := "intro text here\n# Title\nbody body body body"
	got, _ = goSplitText(text, StrategyMarkdown, 8, 0)
	if r := []rune(text); r[got[1].Start] != '#' {
		t.Fatalf("markdown: second chunk starts at %q", string(r[got[1].Start:]))
	}
	if _, err := goSplitText("x", "nope", 10, 0); err == nil {
		t.Fatal("unknown strategy must fail")
	}
}

func TestSplitTextOverlapAndCoverage(t *testing.T) {
	text := "um dois três quatro cinco seis sete oito nove dez onze doze treze catorze quinze"
	chunks, _ := goSplitText(text, StrategyTokens, 5, 2)
	if chunks[0].Start != 0 || chunks[len(chunks)-1].End != len([]rune(text)) {
		t.Fatalf("chunks must cover the text: %v", chunks)
	}
	for i := 1; i < len(chunks); i++ {
		if chunks[i].Start >= chunks[i-1].End {
			t.Fatalf("expected overlap between %v and %v", chunks[i-1], chunks[i])
		}
	}
}

func TestHashing(t *testing.T) {
	if goContentHash(nil) != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatal("sha256 of empty")
	}
	if goSimHash("Olá Mundo") != goSimHash("olá mundo") {
		t.Fatal("simhash must ignore case")
	}
	if goSimHash("...") != 0 {
		t.Fatal("simhash without words must be 0")
	}
}

func TestRRFFuse(t *testing.T) {
	out, err := goRRFFuse([][]string{{"a", "b"}, {"b", "c"}}, 60, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{out[0].ID, out[1].ID, out[2].ID}
	if !reflect.DeepEqual(ids, []string{"b", "a", "c"}) {
		t.Fatalf("got %v", ids)
	}
	if _, err := goRRFFuse([][]string{{"a"}}, 60, []float64{1, 2}, 10); err == nil {
		t.Fatal("bad weights must fail")
	}
}
