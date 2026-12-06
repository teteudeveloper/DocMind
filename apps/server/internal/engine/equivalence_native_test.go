//go:build native && cgo

package engine

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

var fixedTexts = []string{
	"",
	" ",
	"\n\n\n",
	"Olá, mundo! Como você está?",
	"A informação é pública. Ação, coração, pão.",
	"infor-\nmação e trans-\nporte - não - junta",
	"linha um\r\nlinha dois\r\rlinha três\r\n\r\n\r\n\r\nfim",
	"a\u00adb\u200bc\ufeffd\u2060e\u200f",
	"espaços\u00a0não\u2003quebráveis\u3000aqui\tTab",
	"controle\x01\x02\x7f\u0085caracteres",
	"e\u0301 combinado vira é",
	"emoji 😀👍🏽 família 👨\u200d👩\u200d👧 bandeira 🇧🇷!",
	"# Título\n\nIntrodução do texto.\n\n## Seção 1\nCorpo da seção um. Mais uma frase!\n\n### Sub\n- item a\n- item b\n\n## Seção 2\nFim?",
	"Fim de frase… Outra frase? Sim! Não.",
	"数字123 и кириллица, ελληνικά ٣٤٥ हिन्दी",
	"   espaços    demais    entre   palavras   ",
	"line\u2028sep\u2029para",
	"a.b.c..d...e",
}

var alphabet = []rune("abcdeéãçÁ0123 \n\n\t.,!?…#-\r\u00ad\u00a0😀漢\u0301")

func randomTexts(n int) []string {
	r := rand.New(rand.NewSource(42))
	out := make([]string, n)
	for i := range out {
		size := r.Intn(400)
		var b strings.Builder
		for j := 0; j < size; j++ {
			b.WriteRune(alphabet[r.Intn(len(alphabet))])
		}
		out[i] = b.String()
	}
	return out
}

func allTexts() []string {
	texts := append([]string{}, fixedTexts...)
	long := strings.Repeat(fixedTexts[12]+"\n\n", 30)
	texts = append(texts, long)
	return append(texts, randomTexts(300)...)
}

func TestBackendIsRust(t *testing.T) {
	if Backend() != "rust" || NativeVersion() == "" {
		t.Fatalf("backend=%s version=%q", Backend(), NativeVersion())
	}
}

func TestNormalizeEquivalence(t *testing.T) {
	for _, text := range allTexts() {
		for _, dh := range []bool{true, false} {
			if got, want := NormalizeText(text, dh), goNormalizeText(text, dh); got != want {
				t.Fatalf("normalize(%q, %v): rust=%q go=%q", text, dh, got, want)
			}
		}
	}
}

func TestTokenSpansEquivalence(t *testing.T) {
	for _, text := range allTexts() {
		if got, want := TokenSpans(text), goTokenSpans(text); !reflect.DeepEqual(got, want) {
			t.Fatalf("token_spans(%q): rust=%v go=%v", text, got, want)
		}
	}
}

func TestSplitTextEquivalence(t *testing.T) {
	params := [][2]int{{1, 0}, {2, 1}, {3, 0}, {5, 2}, {8, 0}, {16, 4}, {64, 8}, {512, 64}, {4, 10}, {6, -3}}
	for _, text := range allTexts() {
		for _, raw := range []string{text, goNormalizeText(text, true)} {
			for _, s := range Strategies {
				for _, p := range params {
					got, err1 := SplitText(raw, s, p[0], p[1])
					want, err2 := goSplitText(raw, s, p[0], p[1])
					if (err1 == nil) != (err2 == nil) || !reflect.DeepEqual(got, want) {
						t.Fatalf("split(%q, %s, %v): rust=%v,%v go=%v,%v", raw, s, p, got, err1, want, err2)
					}
				}
			}
		}
	}
}

func TestSplitTextErrors(t *testing.T) {
	if _, err := SplitText("x", "nope", 10, 0); err == nil {
		t.Fatal("unknown strategy must fail")
	}
	if _, err := SplitText("x", StrategyTokens, 0, 0); err == nil {
		t.Fatal("max_tokens 0 must fail")
	}
}

func TestHashEquivalence(t *testing.T) {
	for _, text := range allTexts() {
		if got, want := ContentHash([]byte(text)), goContentHash([]byte(text)); got != want {
			t.Fatalf("content_hash(%q): rust=%s go=%s", text, got, want)
		}
		if got, want := SimHash(text), goSimHash(text); got != want {
			t.Fatalf("simhash(%q): rust=%d go=%d", text, got, want)
		}
	}
	if ContentHash(nil) != goContentHash(nil) {
		t.Fatal("content_hash(nil)")
	}
}

func TestInvalidUTF8FallsBack(t *testing.T) {
	bad := "ok \xff\xfe bad \xc3"
	if NormalizeText(bad, true) != goNormalizeText(bad, true) {
		t.Fatal("normalize invalid utf8")
	}
	if !reflect.DeepEqual(TokenSpans(bad), goTokenSpans(bad)) {
		t.Fatal("tokens invalid utf8")
	}
}

func TestRRFEquivalence(t *testing.T) {
	cases := []struct {
		rankings [][]string
		weights  []float64
		k        float64
		topK     int
	}{
		{[][]string{{"a", "b"}, {"b", "c"}}, nil, 60, 10},
		{[][]string{}, nil, 60, 10},
		{[][]string{{}, {}}, nil, 60, 10},
		{[][]string{{"x", "x", "y", "x"}}, nil, 60, 10},      // duplicates
		{[][]string{{"a", "b"}, {"b", "a"}}, nil, 60, 10},    // exact tie
		{[][]string{{"b", "a"}, {"a", "b"}}, nil, 60, 10},    // tie, other order
		{[][]string{{"z"}, {"a"}}, nil, 60, 10},              // tie broken by rank vector
		{[][]string{{}, {"z", "a"}, {"a", "z"}}, nil, 1, 10}, // tie broken by id
		{[][]string{{"a", "b", "c"}, {"c"}}, []float64{0.5, 2}, 60, 2},
		{[][]string{{"a", "b", "c"}, {"c", "d"}}, []float64{1, 1}, 0.5, 0},
		{[][]string{{"a", "b"}, {"c", "d"}}, []float64{0, 0}, 60, 10}, // zero scores
	}
	r := rand.New(rand.NewSource(7))
	ids := []string{"id-01", "id-02", "id-10", "id-1", "ID-3", "é", "a", "b"}
	for i := 0; i < 300; i++ {
		var rankings [][]string
		for j := r.Intn(4); j >= 0; j-- {
			var ranking []string
			for l := r.Intn(8); l > 0; l-- {
				ranking = append(ranking, ids[r.Intn(len(ids))])
			}
			rankings = append(rankings, ranking)
		}
		var weights []float64
		if r.Intn(2) == 0 {
			for range rankings {
				weights = append(weights, float64(r.Intn(3)))
			}
		}
		cases = append(cases, struct {
			rankings [][]string
			weights  []float64
			k        float64
			topK     int
		}{rankings, weights, float64(1 + r.Intn(80)), r.Intn(10)})
	}
	for _, c := range cases {
		got, err1 := RRFFuse(c.rankings, c.k, c.weights, c.topK)
		want, err2 := goRRFFuse(c.rankings, c.k, c.weights, c.topK)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("rrf %v: errors differ: %v vs %v", c, err1, err2)
		}
		if len(got) != len(want) {
			t.Fatalf("rrf %v: rust=%v go=%v", c, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("rrf %v: rust=%v go=%v", c, got, want)
			}
		}
	}
	for _, bad := range []struct {
		w []float64
		k float64
	}{{[]float64{1, 2}, 60}, {nil, 0}, {nil, -1}} {
		if _, err := RRFFuse([][]string{{"a"}}, bad.k, bad.w, 10); err == nil {
			t.Fatalf("rrf must fail for %v", bad)
		}
	}
}
