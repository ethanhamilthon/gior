//! Token usage reported by the provider.

use serde::{Deserialize, Serialize};

/// Token counts of one request (or a sum of them). `input_tokens` includes `cached_tokens`.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Usage {
    pub input_tokens: i64,
    pub cached_tokens: i64,
    pub output_tokens: i64,
    pub reasoning_tokens: i64,
    pub total_tokens: i64,
}
impl Usage {
    pub fn add(&mut self, u: &Self) {
        self.input_tokens += u.input_tokens;
        self.cached_tokens += u.cached_tokens;
        self.output_tokens += u.output_tokens;
        self.reasoning_tokens += u.reasoning_tokens;
        self.total_tokens += u.total_tokens;
    }
}
