//! Running a tool call of the agent: the `lua` tool, with the `lua_start` and `lua_end`
//! hooks around it.

use super::Run;
use crate::hooks;
use crate::types::{ToolCall, ToolOutput};
use serde_json::json;

impl Run {
    pub(super) async fn call_tool(&self, call: &ToolCall) -> ToolOutput {
        let (out, err, images) = if self.cancel.is_cancelled() {
            (String::new(), Some("interrupted by user".into()), vec![])
        } else if call.name == "lua" {
            return self.call_lua(call).await;
        } else {
            let err = format!("unknown tool {:?}", call.name);
            (String::new(), Some(err), vec![])
        };
        output(call, out, err, images)
    }

    /// Run a `lua` tool call, with the `lua_start` and `lua_end` hooks around it.
    async fn call_lua(&self, call: &ToolCall) -> ToolOutput {
        let (vm, args, cancel) = (self.vm.clone(), call.args.clone(), self.cancel.clone());
        let code = serde_json::from_str::<serde_json::Value>(&args)
            .ok()
            .and_then(|v| v["code"].as_str().map(String::from))
            .unwrap_or_default();
        hooks::emit("lua_start", json!({"code": code}));
        let start = std::time::Instant::now();
        let (out, err, images) = tokio::task::spawn_blocking(move || vm.run(&args, &cancel))
            .await
            .unwrap_or_else(|e| (String::new(), Some(e.to_string()), vec![]));
        let ms = start.elapsed().as_millis() as u64;
        let o = output(call, out, err, images);
        let data = json!({"code": code, "output": o.output, "ms": ms, "is_error": o.is_error});
        hooks::emit("lua_end", data);
        o
    }
}

/// The tool output of `call`: what it printed, then its error, if any.
fn output(call: &ToolCall, out: String, err: Option<String>, images: Vec<String>) -> ToolOutput {
    let is_error = err.is_some();
    let output = match err {
        Some(e) if out.is_empty() => e,
        Some(e) => format!("{out}\n{e}"),
        None => out,
    };
    ToolOutput {
        call_id: call.id.clone(),
        output,
        is_error,
        images,
    }
}

#[cfg(test)]
#[path = "call_tests.rs"]
mod tests;
