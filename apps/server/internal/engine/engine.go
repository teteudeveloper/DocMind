// Package engine is the CPU-bound text engine: normalization, tokens, chunking, hashing and
// Reciprocal Rank Fusion.
//
// Two implementations return the same results:
//
//   - the pure Go reference in reference.go, always compiled. It is the specification;
//   - the Rust engine in crates/docmind-engine, linked with cgo when the binary is built with
//     the "native" tag (go build -tags native). See backend_native.go.
//
// Offsets are Unicode code point indexes, never byte offsets. Only pure, deterministic work
// lives here (ADR-0003): no network, database or filesystem access.
package engine

import "fmt"

// Span is a half-open code point range [Start, End).
type Span struct {
	Start int
	End   int
}

// ChunkSpan is one chunk produced by SplitText.
type ChunkSpan struct {
	Start  int
	End    int
	Tokens int
}

// Fused is one item of a Reciprocal Rank Fusion result.
type Fused struct {
	ID    string
	Score float64
}

// Strategy names accepted by SplitText.
const (
	StrategyTokens    = "tokens"
	StrategyRecursive = "recursive"
	StrategyMarkdown  = "markdown"
	StrategySentence  = "sentence"
)

// Strategies lists every chunking strategy.
var Strategies = []string{StrategyTokens, StrategyRecursive, StrategyMarkdown, StrategySentence}

type strategy uint8

const (
	stratTokens strategy = iota
	stratRecursive
	stratMarkdown
	stratSentence
)

func parseStrategy(name string) (strategy, error) {
	switch name {
	case StrategyTokens:
		return stratTokens, nil
	case StrategyRecursive:
		return stratRecursive, nil
	case StrategyMarkdown:
		return stratMarkdown, nil
	case StrategySentence:
		return stratSentence, nil
	}
	return 0, fmt.Errorf("unknown strategy '%s'", name)
}

// CountTokens returns the number of approximate tokens of the text.
func CountTokens(text string) int { return len(TokenSpans(text)) }

// CountTokensBatch counts tokens of several texts.
func CountTokensBatch(texts []string) []int {
	out := make([]int, len(texts))
	for i, t := range texts {
		out[i] = CountTokens(t)
	}
	return out
}

// Substring returns the runes in [start, end), clamped to the slice.
func Substring(runes []rune, start, end int) string {
	start = max(start, 0)
	end = min(end, len(runes))
	if start >= end {
		return ""
	}
	return string(runes[start:end])
}
