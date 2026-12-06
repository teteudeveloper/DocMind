package engine

// Pure Go reference implementation. crates/docmind-engine must return the same results;
// equivalence_native_test.go checks it.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ---------------------------------------------------------------- character classes

func isSpaceLike(c rune) bool {
	return c == '\t' || c == '\u00a0' || c == '\u1680' || (c >= '\u2000' && c <= '\u200a') ||
		c == '\u202f' || c == '\u205f' || c == '\u3000'
}

func isDroppedFormat(c rune) bool {
	return c == '\u00ad' || (c >= '\u200b' && c <= '\u200f') || c == '\u2060' || c == '\ufeff'
}

func isControl(c rune) bool {
	return c < 0x20 || (c >= 0x7f && c <= 0x9f)
}

func isWhitespace(c rune) bool {
	switch c {
	case ' ', '\n', '\r', '\u000b', '\u000c', '\u0085', '\u2028', '\u2029':
		return true
	}
	return isSpaceLike(c)
}

// isWord matches Rust's char::is_alphanumeric: Alphabetic or Numeric.
func isWord(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.Is(unicode.Other_Alphabetic, c)
}

// ---------------------------------------------------------------- normalization

func goNormalizeText(text string, dehyphenate bool) string {
	nfc := norm.NFC.String(text)
	replaced := strings.ReplaceAll(strings.ReplaceAll(nfc, "\r\n", "\n"), "\r", "\n")

	cleaned := make([]rune, 0, len(replaced))
	for _, c := range replaced {
		switch {
		case c == '\n':
			cleaned = append(cleaned, c)
		case isSpaceLike(c):
			cleaned = append(cleaned, ' ')
		case isControl(c) || isDroppedFormat(c):
			continue
		default:
			cleaned = append(cleaned, c)
		}
	}
	if dehyphenate {
		cleaned = dehyphenateRunes(cleaned)
	}

	lines := strings.Split(string(cleaned), "\n")
	for i, line := range lines {
		parts := strings.Split(line, " ")
		kept := parts[:0]
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		lines[i] = strings.Join(kept, " ")
	}
	joined := strings.Join(lines, "\n")

	var b strings.Builder
	b.Grow(len(joined))
	newlines := 0
	for _, c := range joined {
		if c == '\n' {
			newlines++
			if newlines <= 2 {
				b.WriteRune(c)
			}
		} else {
			newlines = 0
			b.WriteRune(c)
		}
	}
	return strings.Trim(b.String(), "\n ")
}

func dehyphenateRunes(chars []rune) []rune {
	n := len(chars)
	out := make([]rune, 0, n)
	for i := 0; i < n; i++ {
		if chars[i] == '-' && i > 0 && i+2 < n && chars[i+1] == '\n' && isWord(chars[i-1]) && isWord(chars[i+2]) {
			i++ // skip "-" and "\n"
			continue
		}
		out = append(out, chars[i])
	}
	return out
}

// ---------------------------------------------------------------- tokens

func goTokenSpans(text string) []Span {
	spans := []Span{}
	start := -1
	i := 0
	for _, c := range text {
		if isWord(c) {
			if start < 0 {
				start = i
			}
			i++
			continue
		}
		if start >= 0 {
			spans = append(spans, Span{start, i})
			start = -1
		}
		if !isWhitespace(c) {
			spans = append(spans, Span{i, i + 1})
		}
		i++
	}
	if start >= 0 {
		spans = append(spans, Span{start, i})
	}
	return spans
}

// ---------------------------------------------------------------- chunking

const headingScore = 5

func isSentenceEnd(token []rune) bool {
	if len(token) != 1 {
		return false
	}
	switch token[0] {
	case '.', '!', '?', '…':
		return true
	}
	return false
}

func boundaryScores(chars []rune, spans []Span, s strategy) []uint8 {
	scores := make([]uint8, len(spans))
	for i := 1; i < len(spans); i++ {
		if s == stratTokens {
			scores[i] = 1
			continue
		}
		gap := chars[spans[i-1].End:spans[i].Start]
		newlines := 0
		for _, c := range gap {
			if c == '\n' {
				newlines++
			}
		}
		prev := chars[spans[i-1].Start:spans[i-1].End]
		sentenceEnd := isSentenceEnd(prev) && len(gap) > 0
		if s == stratSentence {
			switch {
			case newlines >= 1 || sentenceEnd:
				scores[i] = 2
			case len(gap) > 0:
				scores[i] = 1
			}
			continue
		}
		var base uint8
		switch {
		case newlines >= 2:
			base = 4
		case newlines == 1:
			base = 3
		case sentenceEnd:
			base = 2
		case len(gap) > 0:
			base = 1
		}
		if s == stratMarkdown && newlines >= 1 && chars[spans[i].Start] == '#' {
			base = headingScore
		}
		scores[i] = base
	}
	return scores
}

func goSplitText(text, strategyName string, maxTokens, overlapTokens int) ([]ChunkSpan, error) {
	s, err := parseStrategy(strategyName)
	if err != nil {
		return nil, err
	}
	if maxTokens < 1 {
		return nil, errors.New("max_tokens must be at least 1")
	}
	if overlapTokens < 0 {
		overlapTokens = 0
	}
	overlap := min(overlapTokens, maxTokens-1)
	chars := []rune(text)
	spans := goTokenSpans(text)
	n := len(spans)
	chunks := []ChunkSpan{}
	if n == 0 {
		return chunks, nil
	}
	scores := boundaryScores(chars, spans, s)
	minSize := max(maxTokens/4, 1)
	start := 0
	for start < n {
		end := min(start+maxTokens, n)
		cut := n
		if end != n {
			cut = end
			best := -1
			for c := start + minSize; c <= end && c < len(scores); c++ {
				if int(scores[c]) >= best {
					best = int(scores[c])
					cut = c
				}
			}
		}
		chunks = append(chunks, ChunkSpan{Start: spans[start].Start, End: spans[cut-1].End, Tokens: cut - start})
		if cut >= n {
			break
		}
		// No overlap across a Markdown heading: the next chunk starts at the heading.
		if scores[cut] == headingScore {
			start = cut
		} else {
			start = max(max(cut-overlap, 0), start+1)
		}
	}
	return chunks, nil
}

// ---------------------------------------------------------------- hashing

const (
	fnvOffset uint64 = 0xcbf29ce484222325
	fnvPrime  uint64 = 0x00000100000001b3
)

func goContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fnv1a64(data []byte) uint64 {
	h := fnvOffset
	for _, b := range data {
		h ^= uint64(b)
		h *= fnvPrime
	}
	return h
}

func goSimHash(text string) uint64 {
	chars := []rune(text)
	var weights [64]int64
	found := false
	for _, sp := range goTokenSpans(text) {
		if !isWord(chars[sp.Start]) {
			continue
		}
		found = true
		token := strings.ToLower(string(chars[sp.Start:sp.End]))
		h := fnv1a64([]byte(token))
		for bit := 0; bit < 64; bit++ {
			if (h>>bit)&1 == 1 {
				weights[bit]++
			} else {
				weights[bit]--
			}
		}
	}
	if !found {
		return 0
	}
	var value uint64
	for bit, w := range weights {
		if w > 0 {
			value |= 1 << bit
		}
	}
	return value
}

// ---------------------------------------------------------------- fusion

const missingRank = 1 << 62

func goRRFFuse(rankings [][]string, k float64, weights []float64, topK int) ([]Fused, error) {
	if weights != nil && len(weights) != len(rankings) {
		return nil, errors.New("weights must have one value per ranking")
	}
	if k <= 0 {
		return nil, errors.New("k must be positive")
	}
	var order []string
	scores := map[string]float64{}
	ranks := map[string][]int{}
	for i, ranking := range rankings {
		w := 1.0
		if weights != nil {
			w = weights[i]
		}
		seen := map[string]bool{}
		for pos0, item := range ranking {
			if seen[item] {
				continue
			}
			seen[item] = true
			position := pos0 + 1
			if _, ok := scores[item]; !ok {
				scores[item] = 0
				r := make([]int, len(rankings))
				for j := range r {
					r[j] = missingRank
				}
				ranks[item] = r
				order = append(order, item)
			}
			scores[item] += w / (k + float64(position))
			ranks[item][i] = position
		}
	}
	sort.SliceStable(order, func(x, y int) bool {
		a, b := order[x], order[y]
		if scores[a] != scores[b] {
			return scores[a] > scores[b]
		}
		ra, rb := ranks[a], ranks[b]
		for j := range ra {
			if ra[j] != rb[j] {
				return ra[j] < rb[j]
			}
		}
		return a < b
	})
	if topK < 0 {
		topK = 0
	}
	if len(order) > topK {
		order = order[:topK]
	}
	out := make([]Fused, len(order))
	for i, id := range order {
		out[i] = Fused{ID: id, Score: scores[id]}
	}
	return out, nil
}
