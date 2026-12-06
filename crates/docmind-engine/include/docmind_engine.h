/* C ABI of the DocMind native engine (crates/docmind-engine/src/ffi.rs).
 * Every function returns DM_OK (0) or an error code. Buffers returned by the
 * library must be released with the matching dm_free_* function. */
#ifndef DOCMIND_ENGINE_H
#define DOCMIND_ENGINE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define DM_OK 0
#define DM_ERR_UTF8 1
#define DM_ERR_STRATEGY 2
#define DM_ERR_MAX_TOKENS 3
#define DM_ERR_WEIGHTS 4
#define DM_ERR_K 5
#define DM_ERR_NULL 6
#define DM_ERR_PANIC 99

/* Static NUL-terminated version string. Do not free. */
const char *dm_version(void);

int32_t dm_normalize_text(const uint8_t *ptr, size_t len, uint8_t dehyphenate,
                          uint8_t **out_ptr, size_t *out_len);

/* out: 2 * count u64 values (start, end). Free with dm_free_u64(out, 2 * count). */
int32_t dm_token_spans(const uint8_t *ptr, size_t len, uint64_t **out_ptr, size_t *out_count);

/* strategy: 0 tokens, 1 recursive, 2 markdown, 3 sentence.
 * out: 3 * count u64 values (start, end, tokens). Free with dm_free_u64(out, 3 * count). */
int32_t dm_split_text(const uint8_t *ptr, size_t len, uint8_t strategy, size_t max_tokens,
                      size_t overlap_tokens, uint64_t **out_ptr, size_t *out_count);

/* Writes 64 lowercase hex characters (no NUL) into out. */
int32_t dm_content_hash(const uint8_t *ptr, size_t len, uint8_t *out);

int32_t dm_simhash(const uint8_t *ptr, size_t len, uint64_t *out);

/* Ranking i is items[offsets[i] .. offsets[i + 1]]; offsets has n_rankings + 1 entries.
 * weights is NULL or has n_rankings entries. */
int32_t dm_rrf_fuse(const uint32_t *items, const size_t *offsets, size_t n_rankings,
                    const double *weights, double k, size_t top_k, uint32_t **out_ids,
                    double **out_scores, size_t *out_count);

void dm_free_bytes(uint8_t *ptr, size_t len);
void dm_free_u64(uint64_t *ptr, size_t n);
void dm_free_u32(uint32_t *ptr, size_t n);
void dm_free_f64(double *ptr, size_t n);

#ifdef __cplusplus
}
#endif

#endif /* DOCMIND_ENGINE_H */
