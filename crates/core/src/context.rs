//! Usage totals for Lua session inspection.
use crate::types::{Message, Session, Usage};
pub fn context(s: &Session) -> (Usage, i64) {
    let mut total = Usage::default();
    let mut last = 0;
    for m in &s.messages {
        if let Message::Usage(u) = m {
            total.add(u);
            last = u.total_tokens;
        }
    }
    (total, last)
}
