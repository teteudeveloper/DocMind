//! Reciprocal Rank Fusion over integer item ids.
//!
//! Callers assign ids in ascending order of the original string ids, so comparing ids
//! is the same as comparing strings (the final tie-break of the reference).

use std::cmp::Ordering;
use std::collections::{HashMap, HashSet};

const MISSING: usize = 1 << 62;

#[derive(Debug, PartialEq, Eq)]
pub enum FuseError {
    BadWeights,
    BadK,
}

pub fn rrf_fuse<T: Copy + Eq + std::hash::Hash + Ord>(
    rankings: &[Vec<T>],
    k: f64,
    weights: Option<&[f64]>,
    top_k: usize,
) -> Result<Vec<(T, f64)>, FuseError> {
    if let Some(w) = weights {
        if w.len() != rankings.len() {
            return Err(FuseError::BadWeights);
        }
    }
    if k <= 0.0 {
        return Err(FuseError::BadK);
    }
    let mut order: Vec<T> = Vec::new();
    let mut scores: HashMap<T, f64> = HashMap::new();
    let mut ranks: HashMap<T, Vec<usize>> = HashMap::new();
    for (i, ranking) in rankings.iter().enumerate() {
        let w = weights.map_or(1.0, |w| w[i]);
        let mut seen: HashSet<T> = HashSet::new();
        for (position0, item) in ranking.iter().enumerate() {
            if !seen.insert(*item) {
                continue;
            }
            let position = position0 + 1;
            if !scores.contains_key(item) {
                scores.insert(*item, 0.0);
                ranks.insert(*item, vec![MISSING; rankings.len()]);
                order.push(*item);
            }
            *scores.get_mut(item).expect("present") += w / (k + position as f64);
            ranks.get_mut(item).expect("present")[i] = position;
        }
    }
    order.sort_by(|a, b| {
        scores[b]
            .partial_cmp(&scores[a])
            .unwrap_or(Ordering::Equal)
            .then_with(|| ranks[a].cmp(&ranks[b]))
            .then_with(|| a.cmp(b))
    });
    Ok(order
        .into_iter()
        .take(top_k)
        .map(|d| (d, scores[&d]))
        .collect())
}

#[cfg(test)]
mod tests {
    use super::{FuseError, rrf_fuse};

    #[test]
    fn fuses_two_lists() {
        let out = rrf_fuse(&[vec!["a", "b"], vec!["b", "c"]], 60.0, None, 10).unwrap();
        let ids: Vec<&str> = out.iter().map(|(d, _)| *d).collect();
        assert_eq!(ids, vec!["b", "a", "c"]);
    }

    #[test]
    fn rejects_bad_input() {
        assert_eq!(
            rrf_fuse(&[vec![1u32]], 60.0, Some(&[1.0, 2.0]), 10),
            Err(FuseError::BadWeights)
        );
        assert_eq!(rrf_fuse(&[vec![1u32]], 0.0, None, 10), Err(FuseError::BadK));
    }
}
