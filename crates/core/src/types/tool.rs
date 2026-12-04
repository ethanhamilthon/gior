//! Helpers for streaming tool calls.

use super::ToolCall;

impl ToolCall {
    /// Parse `args` (possibly partial, still streaming JSON) into `input`.
    pub fn parse_input(&mut self) {
        self.input = serde_json::from_str(&partial_json_fixer::fix_json(&self.args)).ok();
    }
}

#[cfg(test)]
#[path = "tool_tests.rs"]
mod tests;
