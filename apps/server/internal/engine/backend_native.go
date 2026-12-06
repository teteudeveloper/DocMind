//go:build native && cgo

package engine

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../crates/docmind-engine/include
#cgo LDFLAGS: ${SRCDIR}/../../../../target/release/libdocmind_engine.a -lm -ldl -lpthread
#include <stdlib.h>
#include "docmind_engine.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"sort"
	"unicode/utf8"
	"unsafe"
)

// Backend names the implementation behind this package: "go" or "rust".
func Backend() string { return "rust" }

// NativeVersion is the Rust engine version.
func NativeVersion() string { return C.GoString(C.dm_version()) }

func textPtr(s string) (*C.uint8_t, C.size_t) {
	if len(s) == 0 {
		return nil, 0
	}
	return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))), C.size_t(len(s))
}

func statusError(rc C.int32_t) error {
	switch rc {
	case C.DM_ERR_UTF8:
		return errors.New("text is not valid UTF-8")
	case C.DM_ERR_STRATEGY:
		return errors.New("unknown strategy")
	case C.DM_ERR_MAX_TOKENS:
		return errors.New("max_tokens must be at least 1")
	case C.DM_ERR_WEIGHTS:
		return errors.New("weights must have one value per ranking")
	case C.DM_ERR_K:
		return errors.New("k must be positive")
	case C.DM_ERR_NULL:
		return errors.New("native engine: invalid pointer")
	default:
		return fmt.Errorf("native engine failed with status %d", int(rc))
	}
}

// Go strings may hold invalid UTF-8, which Rust rejects. Those inputs use the Go reference,
// so the result is the same by construction.

// NormalizeText applies NFC, removes control and format characters, collapses spaces, joins
// words hyphenated across lines (when dehyphenate is true) and keeps at most one empty line.
func NormalizeText(text string, dehyphenate bool) string {
	if !utf8.ValidString(text) {
		return goNormalizeText(text, dehyphenate)
	}
	p, n := textPtr(text)
	var out *C.uint8_t
	var outLen C.size_t
	var dh C.uint8_t
	if dehyphenate {
		dh = 1
	}
	if rc := C.dm_normalize_text(p, n, dh, &out, &outLen); rc != C.DM_OK {
		return goNormalizeText(text, dehyphenate)
	}
	defer C.dm_free_bytes(out, outLen)
	return C.GoStringN((*C.char)(unsafe.Pointer(out)), C.int(outLen))
}

// TokenSpans returns approximate tokens: runs of letters/digits, and each other non-space char.
func TokenSpans(text string) []Span {
	if !utf8.ValidString(text) {
		return goTokenSpans(text)
	}
	p, n := textPtr(text)
	var out *C.uint64_t
	var count C.size_t
	if rc := C.dm_token_spans(p, n, &out, &count); rc != C.DM_OK {
		return goTokenSpans(text)
	}
	spans := make([]Span, int(count))
	if count == 0 {
		return spans
	}
	defer C.dm_free_u64(out, 2*count)
	raw := unsafe.Slice((*uint64)(unsafe.Pointer(out)), 2*int(count))
	for i := range spans {
		spans[i] = Span{int(raw[2*i]), int(raw[2*i+1])}
	}
	return spans
}

// SplitText splits text into chunks of at most maxTokens tokens, cutting at the best boundary
// of the strategy, with overlapTokens of overlap.
func SplitText(text, strategy string, maxTokens, overlapTokens int) ([]ChunkSpan, error) {
	s, err := parseStrategy(strategy)
	if err != nil {
		return nil, err
	}
	if maxTokens < 1 {
		return nil, errors.New("max_tokens must be at least 1")
	}
	if !utf8.ValidString(text) {
		return goSplitText(text, strategy, maxTokens, overlapTokens)
	}
	overlapTokens = max(overlapTokens, 0)
	p, n := textPtr(text)
	var out *C.uint64_t
	var count C.size_t
	rc := C.dm_split_text(p, n, C.uint8_t(s), C.size_t(maxTokens), C.size_t(overlapTokens), &out, &count)
	if rc != C.DM_OK {
		return nil, statusError(rc)
	}
	chunks := make([]ChunkSpan, int(count))
	if count == 0 {
		return chunks, nil
	}
	defer C.dm_free_u64(out, 3*count)
	raw := unsafe.Slice((*uint64)(unsafe.Pointer(out)), 3*int(count))
	for i := range chunks {
		chunks[i] = ChunkSpan{int(raw[3*i]), int(raw[3*i+1]), int(raw[3*i+2])}
	}
	return chunks, nil
}

// ContentHash returns the hex SHA-256 of the data.
func ContentHash(data []byte) string {
	var p *C.uint8_t
	if len(data) > 0 {
		p = (*C.uint8_t)(unsafe.Pointer(&data[0]))
	}
	var out [64]byte
	if rc := C.dm_content_hash(p, C.size_t(len(data)), (*C.uint8_t)(unsafe.Pointer(&out[0]))); rc != C.DM_OK {
		return goContentHash(data)
	}
	return string(out[:])
}

// SimHash returns a 64-bit SimHash of the lowercase word tokens (FNV-1a per token).
func SimHash(text string) uint64 {
	if !utf8.ValidString(text) {
		return goSimHash(text)
	}
	p, n := textPtr(text)
	var out C.uint64_t
	if rc := C.dm_simhash(p, n, &out); rc != C.DM_OK {
		return goSimHash(text)
	}
	return uint64(out)
}

// RRFFuse fuses rankings with Reciprocal Rank Fusion. Ties go to the better rank in the earlier
// list, then to the smaller id.
//
// Strings never cross the FFI: distinct ids get u32 indexes in ascending string order, so the
// final integer tie-break equals the string tie-break of the reference.
func RRFFuse(rankings [][]string, k float64, weights []float64, topK int) ([]Fused, error) {
	if weights != nil && len(weights) != len(rankings) {
		return nil, errors.New("weights must have one value per ranking")
	}
	if k <= 0 {
		return nil, errors.New("k must be positive")
	}
	topK = max(topK, 0)

	index := map[string]uint32{}
	for _, r := range rankings {
		for _, id := range r {
			index[id] = 0
		}
	}
	names := make([]string, 0, len(index))
	for id := range index {
		names = append(names, id)
	}
	sort.Strings(names)
	for i, id := range names {
		index[id] = uint32(i)
	}

	items := make([]C.uint32_t, 0)
	offsets := make([]C.size_t, 1, len(rankings)+1)
	for _, r := range rankings {
		for _, id := range r {
			items = append(items, C.uint32_t(index[id]))
		}
		offsets = append(offsets, C.size_t(len(items)))
	}
	var itemsPtr *C.uint32_t
	if len(items) > 0 {
		itemsPtr = &items[0]
	}
	var weightsPtr *C.double
	var cWeights []C.double
	if weights != nil && len(weights) > 0 {
		cWeights = make([]C.double, len(weights))
		for i, w := range weights {
			cWeights[i] = C.double(w)
		}
		weightsPtr = &cWeights[0]
	}
	var outIDs *C.uint32_t
	var outScores *C.double
	var count C.size_t
	rc := C.dm_rrf_fuse(itemsPtr, &offsets[0], C.size_t(len(rankings)), weightsPtr, C.double(k),
		C.size_t(topK), &outIDs, &outScores, &count)
	if rc != C.DM_OK {
		return nil, statusError(rc)
	}
	out := make([]Fused, int(count))
	if count == 0 {
		return out, nil
	}
	defer C.dm_free_u32(outIDs, count)
	defer C.dm_free_f64(outScores, count)
	ids := unsafe.Slice((*uint32)(unsafe.Pointer(outIDs)), int(count))
	scores := unsafe.Slice((*float64)(unsafe.Pointer(outScores)), int(count))
	for i := range out {
		out[i] = Fused{ID: names[ids[i]], Score: scores[i]}
	}
	return out, nil
}
