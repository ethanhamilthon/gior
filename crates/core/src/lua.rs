//! The `lua` tool: a persistent Lua 5.4 VM per session that captures `print`
//! output, enforces a timeout and cancellation, and truncates large outputs.

use crate::tools::RunCtx;
use crate::types::Tool;
use mlua::{HookTriggers, Lua, MultiValue, VmState};
use serde_json::{Value, json};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio_util::sync::CancellationToken;

const TIMEOUT: Duration = Duration::from_secs(120);

pub fn tool() -> Tool {
    Tool {
        name: "lua".into(),
        description: "Run Lua 5.4 code in the session's persistent VM (globals persist between calls). Helpers: fs.read/write/edit/append/delete/grep, sh and spawn (see the system prompt). Returns what the code prints plus the values it returns (a lone expression returns itself).".into(),
        parameters: json!({"type": "object", "properties": {"code": {"type": "string", "description": "The Lua code to run."}}, "required": ["code"]}),
    }
}

/// Stop Lua code in `lua` when the tool call in `ctx` is cancelled or past its deadline.
/// The deadline is read each time: a question to the user pushes it back.
pub fn guard(lua: &Lua, ctx: RunCtx) {
    let _ = lua.set_hook(
        HookTriggers::new().every_nth_instruction(1000),
        move |_, _| match ctx.lock().unwrap().as_ref() {
            Some((c, _)) if c.is_cancelled() => Err(mlua::Error::runtime("interrupted by user")),
            Some((_, d)) if Instant::now() > *d => {
                Err(mlua::Error::runtime(format!("timed out after {TIMEOUT:?}")))
            }
            _ => Ok(VmState::Continue),
        },
    );
}

pub struct Vm {
    lua: Lua,
    out: Arc<Mutex<String>>,
    ctx: RunCtx,
}

fn join(args: &MultiValue, sep: &str) -> String {
    args.iter()
        .map(|v| v.to_string().unwrap_or_else(|_| v.type_name().into()))
        .collect::<Vec<_>>()
        .join(sep)
}

impl Vm {
    pub fn new(session_id: i64) -> mlua::Result<Self> {
        let lua = Lua::new();
        lua.set_app_data(crate::tools::spawn::SessionId(session_id));
        let out = Arc::new(Mutex::new(String::new()));
        let o = out.clone();
        lua.globals().set(
            "print",
            lua.create_function(move |_, args: MultiValue| {
                *o.lock().unwrap() += &(join(&args, "\t") + "\n");
                Ok(())
            })?,
        )?;
        let o = out.clone();
        lua.globals().get::<mlua::Table>("io")?.set(
            "write",
            lua.create_function(move |_, args: MultiValue| {
                *o.lock().unwrap() += &join(&args, "");
                Ok(())
            })?,
        )?;
        let preload = lua
            .globals()
            .get::<mlua::Table>("package")?
            .get::<mlua::Table>("preload")?;
        preload.set(
            "tuse",
            lua.create_function(|lua, _: mlua::MultiValue| crate::config::metadata(lua))?,
        )?;
        let ctx = RunCtx::default();
        lua.set_app_data(ctx.clone());
        guard(&lua, ctx.clone());
        lua.set_app_data(crate::tools::Images::default());
        crate::tools::register(&lua, ctx.clone())?;
        Ok(Self { lua, out, ctx })
    }

    /// Run a tool call: its output, error and attached images.
    pub fn run(
        &self,
        args: &str,
        cancel: &CancellationToken,
    ) -> (String, Option<String>, Vec<String>) {
        let code = match serde_json::from_str::<Value>(args) {
            Ok(v) => v["code"].as_str().unwrap_or_default().to_string(),
            Err(e) => {
                return (
                    String::new(),
                    Some(format!("invalid arguments: {e}")),
                    vec![],
                );
            }
        };
        *self.ctx.lock().unwrap() = Some((cancel.clone(), Instant::now() + TIMEOUT));
        let res = crate::define::apply(&self.lua).and_then(|_| {
            (self
                .lua
                .load(format!("return {code}"))
                .set_name("=lua")
                .into_function())
            .or_else(|_| self.lua.load(&code).set_name("=lua").into_function())
            .and_then(|f| f.call::<MultiValue>(()))
        });
        *self.ctx.lock().unwrap() = None;
        let mut s = std::mem::take(&mut *self.out.lock().unwrap());
        if let Ok(vals) = &res {
            s += &(join(vals, "\n") + "\n");
        }
        let s = crate::tools::truncate(s);
        let images = (self.lua.app_data_mut::<crate::tools::Images>())
            .map(|mut i| std::mem::take(&mut i.0))
            .unwrap_or_default();
        (s, res.err().map(|e| e.to_string()), images)
    }
}
