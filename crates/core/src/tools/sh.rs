//! `sh`: run a bash command in its own process group, with timeout, cwd, env and
//! cancellation; the result table prints as its output plus the exit code. With
//! `spawn = true`, or once past its timeout, the command goes on in the background
//! (`spawn.rs`) instead of being killed.

use super::proc::{Proc, text};
use super::{RunCtx, err, opt, spawn};
use mlua::{Lua, Table, Value};
use std::time::{Duration, Instant};

pub(super) fn sh(
    lua: &Lua,
    ctx: &RunCtx,
    (cmd, o): (String, Option<Table>),
) -> mlua::Result<Value> {
    let timeout = opt::<Option<f64>>(&o, "timeout", None)?.map(Duration::from_secs_f64);
    let cwd = opt::<Option<String>>(&o, "cwd", None)?;
    let mut env = vec![];
    if let Some(t) = opt::<Option<Table>>(&o, "env", None)? {
        for pair in t.pairs::<String, String>() {
            env.push(pair?);
        }
    }
    let mut p = Proc::start(&cmd, cwd, env).map_err(|e| err(format!("sh: {e}")))?;
    let (started, session) = (Instant::now(), spawn::session(lua));
    if opt(&o, "spawn", false)? {
        return Ok(Value::Integer(spawn::adopt(p, cmd, session, started) as i64));
    }
    let run = ctx.lock().unwrap().clone();
    while !p.exited() {
        let partial = || text(&p.out);
        if let Some((cancel, deadline)) = &run {
            if cancel.is_cancelled() {
                return Err(err(format!("sh: interrupted by user\n{}", partial())));
            }
            if Instant::now() > *deadline {
                let out = partial();
                let id = spawn::adopt(p, cmd, session, started);
                let msg = "tool call deadline exceeded, moved to the background";
                return Err(err(format!("sh: {msg} as spawn {id}\n{out}")));
            }
        }
        if timeout.is_some_and(|t| started.elapsed() > t) {
            let out = partial();
            let id = spawn::adopt(p, cmd, session, started);
            let t = result(lua, out, None, true)?;
            t.set("spawn", id)?;
            return Ok(Value::Table(t));
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    let code = p.reap();
    Ok(Value::Table(result(lua, p.collect(), code, false)?))
}

fn result(lua: &Lua, out: String, code: Option<i32>, timed_out: bool) -> mlua::Result<Table> {
    let t = lua.create_table()?;
    t.set("out", out)?;
    t.set("code", code)?;
    t.set("ok", code == Some(0))?;
    t.set("timed_out", timed_out)?;
    t.set_metatable(Some(sh_meta(lua)?))?;
    Ok(t)
}

fn sh_meta(lua: &Lua) -> mlua::Result<Table> {
    if let Ok(Value::Table(m)) = lua.named_registry_value::<Value>("tuse.sh_meta") {
        return Ok(m);
    }
    let methods = lua.create_table()?;
    methods.set(
        "lines",
        lua.create_function(|lua, t: Table| {
            let out: String = t.get("out")?;
            lua.create_sequence_from(out.lines().map(str::to_string))
        })?,
    )?;
    let meta = lua.create_table()?;
    meta.set("__index", methods)?;
    meta.set(
        "__tostring",
        lua.create_function(|_, t: Table| {
            let mut s: String = t.get("out")?;
            if t.get("timed_out")? {
                let id: i64 = t.get("spawn")?;
                s += &format!("\n[timed out, still running in the background as spawn {id}]");
            } else if !t.get::<bool>("ok")? {
                let code: Option<i64> = t.get("code")?;
                s += &format!(
                    "\n[exit code {}]",
                    code.map_or("?".into(), |c| c.to_string())
                );
            }
            Ok(s)
        })?,
    )?;
    lua.set_named_registry_value("tuse.sh_meta", &meta)?;
    Ok(meta)
}
