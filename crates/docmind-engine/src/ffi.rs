//! C ABI used by the Go bridge (`apps/api/internal/engine/backend_native.go`).
//!
//! Conventions:
//! - Text arrives as UTF-8 bytes `(ptr, len)`; `ptr` may be null when `len` is 0.
//! - Offsets in results are code point indexes.
//! - Rust allocates every output buffer; the caller releases it with the matching
//!   `dm_free_*` function. Empty outputs are returned as a null pointer with length 0.
//! - Every function returns a status code (`DM_OK` on success) and never unwinds a panic
//!   across the boundary.

use std::ffi::c_char;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::ptr;

use crate::chunking::{Strategy, split_text};
use crate::fusion::{FuseError, rrf_fuse};
use crate::hashing::{content_hash, simhash};
use crate::normalize::normalize_text;
use crate::tokens::token_spans;

pub const DM_OK: i32 = 0;
pub const DM_ERR_UTF8: i32 = 1;
pub const DM_ERR_STRATEGY: i32 = 2;
pub const DM_ERR_MAX_TOKENS: i32 = 3;
pub const DM_ERR_WEIGHTS: i32 = 4;
pub const DM_ERR_K: i32 = 5;
pub const DM_ERR_NULL: i32 = 6;
pub const DM_ERR_PANIC: i32 = 99;

static VERSION_C: &str = concat!(env!("CARGO_PKG_VERSION"), "\0");

fn guard(f: impl FnOnce() -> i32) -> i32 {
    catch_unwind(AssertUnwindSafe(f)).unwrap_or(DM_ERR_PANIC)
}

/// # Safety
/// `ptr` must point to `len` readable bytes, or be null with `len == 0`.
unsafe fn bytes<'a>(ptr: *const u8, len: usize) -> Option<&'a [u8]> {
    if len == 0 {
        return Some(&[]);
    }
    if ptr.is_null() {
        return None;
    }
    // SAFETY: guaranteed by the caller.
    Some(unsafe { std::slice::from_raw_parts(ptr, len) })
}

/// # Safety
/// Same as [`bytes`].
unsafe fn text<'a>(ptr: *const u8, len: usize) -> Result<&'a str, i32> {
    // SAFETY: forwarded contract.
    let b = unsafe { bytes(ptr, len) }.ok_or(DM_ERR_NULL)?;
    std::str::from_utf8(b).map_err(|_| DM_ERR_UTF8)
}

/// Moves a vector into a caller-owned buffer.
fn leak<T>(v: Vec<T>) -> (*mut T, usize) {
    if v.is_empty() {
        return (ptr::null_mut(), 0);
    }
    let boxed = v.into_boxed_slice();
    let n = boxed.len();
    (Box::into_raw(boxed).cast::<T>(), n)
}

/// # Safety
/// `ptr`/`n` must come from a `leak` of the same element type.
unsafe fn release<T>(ptr: *mut T, n: usize) {
    if ptr.is_null() || n == 0 {
        return;
    }
    // SAFETY: the buffer was created by `leak` with exactly `n` elements.
    drop(unsafe { Box::from_raw(ptr::slice_from_raw_parts_mut(ptr, n)) });
}

fn spans_to_u64(pairs: impl Iterator<Item = [usize; 3]>, width: usize) -> Vec<u64> {
    let mut out = Vec::new();
    for item in pairs {
        out.extend(item[..width].iter().map(|v| *v as u64));
    }
    out
}

/// Version of the engine as a static NUL-terminated string. Never free it.
#[unsafe(no_mangle)]
pub extern "C" fn dm_version() -> *const c_char {
    VERSION_C.as_ptr().cast()
}

/// # Safety
/// Pointers must be valid; outputs receive a buffer to free with `dm_free_bytes`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_normalize_text(
    ptr: *const u8,
    len: usize,
    dehyphenate: u8,
    out_ptr: *mut *mut u8,
    out_len: *mut usize,
) -> i32 {
    guard(|| {
        if out_ptr.is_null() || out_len.is_null() {
            return DM_ERR_NULL;
        }
        // SAFETY: caller contract.
        let input = match unsafe { text(ptr, len) } {
            Ok(t) => t,
            Err(code) => return code,
        };
        let (p, n) = leak(normalize_text(input, dehyphenate != 0).into_bytes());
        // SAFETY: checked non-null above.
        unsafe {
            *out_ptr = p;
            *out_len = n;
        }
        DM_OK
    })
}

/// Token spans as `2 * n` u64 values `(start, end)`. Free with `dm_free_u64(ptr, 2 * n)`.
///
/// # Safety
/// Pointers must be valid.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_token_spans(
    ptr: *const u8,
    len: usize,
    out_ptr: *mut *mut u64,
    out_count: *mut usize,
) -> i32 {
    guard(|| {
        if out_ptr.is_null() || out_count.is_null() {
            return DM_ERR_NULL;
        }
        // SAFETY: caller contract.
        let input = match unsafe { text(ptr, len) } {
            Ok(t) => t,
            Err(code) => return code,
        };
        let spans = token_spans(input);
        let count = spans.len();
        let flat = spans_to_u64(spans.into_iter().map(|(s, e)| [s, e, 0]), 2);
        let (p, _) = leak(flat);
        // SAFETY: checked non-null above.
        unsafe {
            *out_ptr = p;
            *out_count = count;
        }
        DM_OK
    })
}

/// Chunks as `3 * n` u64 values `(start, end, tokens)`. Free with `dm_free_u64(ptr, 3 * n)`.
/// Strategy codes: 0 tokens, 1 recursive, 2 markdown, 3 sentence.
///
/// # Safety
/// Pointers must be valid.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_split_text(
    ptr: *const u8,
    len: usize,
    strategy: u8,
    max_tokens: usize,
    overlap_tokens: usize,
    out_ptr: *mut *mut u64,
    out_count: *mut usize,
) -> i32 {
    guard(|| {
        if out_ptr.is_null() || out_count.is_null() {
            return DM_ERR_NULL;
        }
        let Some(strategy) = Strategy::from_code(strategy) else {
            return DM_ERR_STRATEGY;
        };
        if max_tokens < 1 {
            return DM_ERR_MAX_TOKENS;
        }
        // SAFETY: caller contract.
        let input = match unsafe { text(ptr, len) } {
            Ok(t) => t,
            Err(code) => return code,
        };
        let chunks = split_text(input, strategy, max_tokens, overlap_tokens);
        let count = chunks.len();
        let flat = spans_to_u64(chunks.into_iter().map(|(s, e, t)| [s, e, t]), 3);
        let (p, _) = leak(flat);
        // SAFETY: checked non-null above.
        unsafe {
            *out_ptr = p;
            *out_count = count;
        }
        DM_OK
    })
}

/// Writes the 64 lowercase hex chars of SHA-256 into `out` (no NUL).
///
/// # Safety
/// `out` must have room for 64 bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_content_hash(ptr: *const u8, len: usize, out: *mut u8) -> i32 {
    guard(|| {
        if out.is_null() {
            return DM_ERR_NULL;
        }
        // SAFETY: caller contract.
        let Some(data) = (unsafe { bytes(ptr, len) }) else {
            return DM_ERR_NULL;
        };
        let hex = content_hash(data);
        // SAFETY: `out` has 64 bytes; `hex` is exactly 64 ASCII bytes.
        unsafe { ptr::copy_nonoverlapping(hex.as_ptr(), out, 64) };
        DM_OK
    })
}

/// # Safety
/// Pointers must be valid.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_simhash(ptr: *const u8, len: usize, out: *mut u64) -> i32 {
    guard(|| {
        if out.is_null() {
            return DM_ERR_NULL;
        }
        // SAFETY: caller contract.
        let input = match unsafe { text(ptr, len) } {
            Ok(t) => t,
            Err(code) => return code,
        };
        // SAFETY: checked non-null above.
        unsafe { *out = simhash(input) };
        DM_OK
    })
}

/// Reciprocal Rank Fusion over integer ids.
///
/// `items` holds every ranking back to back; ranking `i` is
/// `items[offsets[i] .. offsets[i + 1]]`, so `offsets` has `n_rankings + 1` entries.
/// `weights` is null or has `n_rankings` entries. The result is `out_count` ids and scores,
/// freed with `dm_free_u32` and `dm_free_f64`.
///
/// # Safety
/// Pointers must be valid for the given sizes.
#[unsafe(no_mangle)]
#[allow(clippy::too_many_arguments)]
pub unsafe extern "C" fn dm_rrf_fuse(
    items: *const u32,
    offsets: *const usize,
    n_rankings: usize,
    weights: *const f64,
    k: f64,
    top_k: usize,
    out_ids: *mut *mut u32,
    out_scores: *mut *mut f64,
    out_count: *mut usize,
) -> i32 {
    guard(|| {
        if out_ids.is_null() || out_scores.is_null() || out_count.is_null() {
            return DM_ERR_NULL;
        }
        if offsets.is_null() {
            return DM_ERR_NULL;
        }
        // SAFETY: `offsets` has `n_rankings + 1` entries.
        let offs = unsafe { std::slice::from_raw_parts(offsets, n_rankings + 1) };
        let total = offs[n_rankings];
        if total > 0 && items.is_null() {
            return DM_ERR_NULL;
        }
        let all: &[u32] = if total == 0 {
            &[]
        } else {
            // SAFETY: `items` has `total` entries.
            unsafe { std::slice::from_raw_parts(items, total) }
        };
        let mut rankings = Vec::with_capacity(n_rankings);
        for i in 0..n_rankings {
            let (a, b) = (offs[i], offs[i + 1]);
            if a > b || b > total {
                return DM_ERR_NULL;
            }
            rankings.push(all[a..b].to_vec());
        }
        let w: Option<&[f64]> = if weights.is_null() {
            None
        } else {
            // SAFETY: `weights` has `n_rankings` entries.
            Some(unsafe { std::slice::from_raw_parts(weights, n_rankings) })
        };
        match rrf_fuse(&rankings, k, w, top_k) {
            Ok(fused) => {
                let count = fused.len();
                let (ids, scores): (Vec<u32>, Vec<f64>) = fused.into_iter().unzip();
                let (ip, _) = leak(ids);
                let (sp, _) = leak(scores);
                // SAFETY: checked non-null above.
                unsafe {
                    *out_ids = ip;
                    *out_scores = sp;
                    *out_count = count;
                }
                DM_OK
            }
            Err(FuseError::BadWeights) => DM_ERR_WEIGHTS,
            Err(FuseError::BadK) => DM_ERR_K,
        }
    })
}

/// # Safety
/// `ptr`/`len` must come from this library.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_free_bytes(ptr: *mut u8, len: usize) {
    // SAFETY: forwarded contract.
    unsafe { release(ptr, len) }
}

/// # Safety
/// `ptr`/`n` must come from this library (`n` is the number of u64 values).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_free_u64(ptr: *mut u64, n: usize) {
    // SAFETY: forwarded contract.
    unsafe { release(ptr, n) }
}

/// # Safety
/// `ptr`/`n` must come from this library.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_free_u32(ptr: *mut u32, n: usize) {
    // SAFETY: forwarded contract.
    unsafe { release(ptr, n) }
}

/// # Safety
/// `ptr`/`n` must come from this library.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dm_free_f64(ptr: *mut f64, n: usize) {
    // SAFETY: forwarded contract.
    unsafe { release(ptr, n) }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn split_round_trip() {
        let t = "a b c d e f";
        let mut out: *mut u64 = ptr::null_mut();
        let mut n = 0usize;
        let rc = unsafe { dm_split_text(t.as_ptr(), t.len(), 0, 2, 0, &mut out, &mut n) };
        assert_eq!(rc, DM_OK);
        assert_eq!(n, 3);
        let v = unsafe { std::slice::from_raw_parts(out, 3 * n) }.to_vec();
        assert_eq!(&v[..3], &[0, 3, 2]);
        unsafe { dm_free_u64(out, 3 * n) };
    }

    #[test]
    fn rejects_bad_utf8_and_strategy() {
        let bad = [0xffu8, 0xfe];
        let mut out: *mut u8 = ptr::null_mut();
        let mut n = 0usize;
        assert_eq!(
            unsafe { dm_normalize_text(bad.as_ptr(), 2, 1, &mut out, &mut n) },
            DM_ERR_UTF8
        );
        let mut o: *mut u64 = ptr::null_mut();
        assert_eq!(
            unsafe { dm_split_text(ptr::null(), 0, 9, 4, 0, &mut o, &mut n) },
            DM_ERR_STRATEGY
        );
    }

    #[test]
    fn rrf_through_ffi() {
        let items = [0u32, 1, 1, 2];
        let offsets = [0usize, 2, 4];
        let (mut ids, mut scores, mut n) = (ptr::null_mut(), ptr::null_mut(), 0usize);
        let rc = unsafe {
            dm_rrf_fuse(
                items.as_ptr(),
                offsets.as_ptr(),
                2,
                ptr::null(),
                60.0,
                10,
                &mut ids,
                &mut scores,
                &mut n,
            )
        };
        assert_eq!(rc, DM_OK);
        let got = unsafe { std::slice::from_raw_parts(ids, n) }.to_vec();
        assert_eq!(got, vec![1, 0, 2]);
        unsafe {
            dm_free_u32(ids, n);
            dm_free_f64(scores, n);
        }
    }
}
