//go:build !native

package engine

// Backend names the implementation behind this package: "go" or "rust".
func Backend() string { return "go" }

// NativeVersion is the Rust engine version, or "" when the Go reference is active.
func NativeVersion() string { return "" }

// NormalizeText applies NFC, removes control and format characters, collapses spaces, joins
// words hyphenated across lines (when dehyphenate is true) and keeps at most one empty line.
func NormalizeText(text string, dehyphenate bool) string { return goNormalizeText(text, dehyphenate) }

// TokenSpans returns approximate tokens: runs of letters/digits, and each other non-space char.
func TokenSpans(text string) []Span { return goTokenSpans(text) }

// SplitText splits text into chunks of at most maxTokens tokens, cutting at the best boundary
// of the strategy, with overlapTokens of overlap.
func SplitText(text, strategy string, maxTokens, overlapTokens int) ([]ChunkSpan, error) {
	return goSplitText(text, strategy, maxTokens, overlapTokens)
}

// ContentHash returns the hex SHA-256 of the data.
func ContentHash(data []byte) string { return goContentHash(data) }

// SimHash returns a 64-bit SimHash of the lowercase word tokens (FNV-1a per token).
func SimHash(text string) uint64 { return goSimHash(text) }

// RRFFuse fuses rankings with Reciprocal Rank Fusion. Ties go to the better rank in the earlier
// list, then to the smaller id.
func RRFFuse(rankings [][]string, k float64, weights []float64, topK int) ([]Fused, error) {
	return goRRFFuse(rankings, k, weights, topK)
}
