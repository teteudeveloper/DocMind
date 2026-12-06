//! DocMind native text engine.
//!
//! Rules (ADR-0003):
//! - Only pure, deterministic, CPU-bound work lives here.
//! - No network, database or filesystem access.
//! - The pure Go implementation in `apps/api/internal/engine/reference.go` is the
//!   specification; this crate must return the same results.

pub mod chars;
pub mod chunking;
pub mod ffi;
pub mod fusion;
pub mod hashing;
pub mod normalize;
pub mod tokens;

/// Version of the native engine, taken from `Cargo.toml`.
pub const VERSION: &str = env!("CARGO_PKG_VERSION");

#[cfg(test)]
mod tests {
    use super::VERSION;

    #[test]
    fn version_is_semver() {
        let parts: Vec<&str> = VERSION.split('.').collect();
        assert_eq!(parts.len(), 3);
        assert!(parts.iter().all(|p| p.parse::<u32>().is_ok()));
    }
}
