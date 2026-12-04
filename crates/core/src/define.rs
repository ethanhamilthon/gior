//! `t.define`: globals the agent VMs get on top of their own (new helpers, or host
//! helpers and stdlib modules replaced or removed). Entries live in the config VM; an
//! agent VM applies them before each tool call, so changes reach running sessions too.

use crate::bridge;
use mlua::{Lua, Value};
use std::sync::Mutex;
use std::sync::atomic::{AtomicU64, Ordering};

/// A path of names (`["fs", "read"]`) and its value in the config VM; nil removes it.
type Entry = (Vec<String>, Value);

/// The entries, in the config VM's app data, in the order they were set.
#[derive(Default)]
struct Defs(Vec<Entry>);

/// What an agent VM applied: the version and the values it replaced.
#[derive(Default)]
struct Applied {
    version: u64,
    orig: Vec<Entry>,
}

static VM: Mutex<Option<Lua>> = Mutex::new(None);
static VERSION: AtomicU64 = AtomicU64::new(0);

fn err(msg: impl Into<String>) -> mlua::Error {
    mlua::Error::runtime(msg.into())
}

/// Set `path` to `v` (a value of the config VM `vm`), dropping what was defined under it.
pub fn set(vm: &Lua, path: Vec<String>, v: Value) -> mlua::Result<()> {
    let name = format!("t.define.{}", path.join("."));
    if path[0] == "print" {
        return Err(err(format!("{name}: print cannot be redefined")));
    }
    if matches!(
        v,
        Value::UserData(_) | Value::Thread(_) | Value::LightUserData(_)
    ) {
        return Err(err(format!("{name}: cannot pass a {}", v.type_name())));
    }
    if vm.app_data_ref::<Defs>().is_none() {
        vm.set_app_data(Defs::default());
    }
    let mut defs = vm.app_data_mut::<Defs>().unwrap();
    defs.0.retain(|(p, _)| !p.starts_with(&path));
    defs.0.push((path, v));
    drop(defs);
    *VM.lock().unwrap() = Some(vm.clone());
    VERSION.fetch_add(1, Ordering::Relaxed);
    Ok(())
}

/// Forget every definition (`/reload`); agent VMs made after it start clean.
pub fn reset() {
    *VM.lock().unwrap() = None;
    VERSION.fetch_add(1, Ordering::Relaxed);
}

/// What is defined at `path` (`Some(nil)`: removed), looking into defined tables too.
pub fn get(vm: &Lua, path: &[String]) -> mlua::Result<Option<Value>> {
    let Some(defs) = vm.app_data_ref::<Defs>() else {
        return Ok(None);
    };
    let Some((p, v)) = defs.0.iter().rev().find(|(p, _)| path.starts_with(p)) else {
        return Ok(None);
    };
    let mut v = v.clone();
    for k in &path[p.len()..] {
        v = match v {
            Value::Table(t) => t.raw_get(k.as_str())?,
            _ => Value::Nil,
        };
    }
    Ok(Some(v))
}

/// Bring `agent`'s globals up to date: put back what the last apply replaced, then set
/// every entry again.
pub fn apply(agent: &Lua) -> mlua::Result<()> {
    let version = VERSION.load(Ordering::Relaxed);
    let mut st = agent.remove_app_data::<Applied>().unwrap_or_default();
    let vm = VM.lock().unwrap().clone();
    let res = match vm {
        Some(vm) if st.version != version => redo(&vm, agent, &mut st.orig),
        _ => Ok(()),
    };
    if res.is_ok() {
        st.version = version;
    }
    agent.set_app_data(st);
    res
}

fn redo(vm: &Lua, agent: &Lua, orig: &mut Vec<Entry>) -> mlua::Result<()> {
    while let Some((p, v)) = orig.pop() {
        put(agent, &p, v)?;
    }
    let list = vm.app_data_ref::<Defs>().map(|d| d.0.clone());
    for (p, v) in list.unwrap_or_default() {
        orig.push((p.clone(), fetch(agent, &p)?));
        put(agent, &p, bridge::copy(vm, agent, v)?)?;
    }
    Ok(())
}

fn fetch(lua: &Lua, path: &[String]) -> mlua::Result<Value> {
    let mut v = Value::Table(lua.globals());
    for k in path {
        v = match v {
            Value::Table(t) => t.raw_get(k.as_str())?,
            _ => return Ok(Value::Nil),
        };
    }
    Ok(v)
}

/// Set `path` in `lua`'s globals, creating missing parent tables.
fn put(lua: &Lua, path: &[String], v: Value) -> mlua::Result<()> {
    let (last, parents) = path.split_last().expect("empty path");
    let mut t = lua.globals();
    for k in parents {
        t = match t.raw_get(k.as_str())? {
            Value::Table(c) => c,
            _ => {
                let c = lua.create_table()?;
                t.raw_set(k.as_str(), &c)?;
                c
            }
        };
    }
    t.raw_set(last.as_str(), v)
}

#[cfg(test)]
#[path = "define_tests.rs"]
mod tests;
