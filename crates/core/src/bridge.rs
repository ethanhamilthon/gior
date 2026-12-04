//! Passing values between two Lua VMs (the config VM and an agent VM). Data is copied
//! deeply, metatables too; a function becomes a wrapper that runs the original in its own
//! VM under the caller's tool call (deadline, cancellation) and hands back its images.

use crate::tools::{Images, RunCtx};
use mlua::{Function, Lua, MultiValue, Table, Value};
use std::collections::HashMap;
use std::ffi::c_void;

/// Tables already copied, so shared and cyclic tables stay shared and cyclic.
type Seen = HashMap<*const c_void, Table>;

fn err(msg: impl Into<String>) -> mlua::Error {
    mlua::Error::runtime(msg.into())
}

/// Copy `v`, a value of VM `from`, into VM `to`.
pub fn copy(from: &Lua, to: &Lua, v: Value) -> mlua::Result<Value> {
    copy_in(from, to, v, &mut HashMap::new())
}

fn copy_in(from: &Lua, to: &Lua, v: Value, seen: &mut Seen) -> mlua::Result<Value> {
    Ok(match v {
        Value::Nil | Value::Boolean(_) | Value::Integer(_) | Value::Number(_) => v,
        Value::String(s) => Value::String(to.create_string(&*s.as_bytes())?),
        Value::Function(f) => Value::Function(wrap(from, to, f)?),
        Value::Table(t) => Value::Table(table(from, to, t, seen)?),
        v => {
            return Err(err(format!(
                "cannot pass a {} between Lua VMs",
                v.type_name()
            )));
        }
    })
}

fn table(from: &Lua, to: &Lua, t: Table, seen: &mut Seen) -> mlua::Result<Table> {
    if let Some(c) = seen.get(&t.to_pointer()) {
        return Ok(c.clone());
    }
    let c = to.create_table()?;
    seen.insert(t.to_pointer(), c.clone());
    for pair in t.pairs::<Value, Value>() {
        let (k, v) = pair?;
        c.raw_set(copy_in(from, to, k, seen)?, copy_in(from, to, v, seen)?)?;
    }
    if let Some(m) = t.metatable() {
        c.set_metatable(Some(table(from, to, m, seen)?))?;
    }
    Ok(c)
}

/// A function of VM `to` that runs `f` in VM `from`.
fn wrap(from: &Lua, to: &Lua, f: Function) -> mlua::Result<Function> {
    let owner = from.weak();
    to.create_function(move |caller, args: MultiValue| {
        let owner = owner
            .try_upgrade()
            .ok_or_else(|| err("the Lua VM of this function is gone"))?;
        call(caller, &owner, &f, args)
    })
}

fn call(caller: &Lua, owner: &Lua, f: &Function, args: MultiValue) -> mlua::Result<MultiValue> {
    let args = args.into_iter().map(|v| copy(caller, owner, v));
    let args = args.collect::<mlua::Result<MultiValue>>()?;
    let run = |lua: &Lua| lua.app_data_ref::<RunCtx>().map(|c| c.clone());
    let (mine, theirs) = (run(caller), run(owner));
    let saved = theirs.as_ref().map(|t| t.lock().unwrap().clone());
    if let (Some(m), Some(t)) = (&mine, &theirs) {
        let now = m.lock().unwrap().clone();
        *t.lock().unwrap() = now;
    }
    let prev = owner.set_app_data(Images::default());
    let res = f.call::<MultiValue>(args);
    let new = owner.remove_app_data::<Images>().map(|i| i.0);
    if let Some(p) = prev {
        owner.set_app_data(p);
    }
    let target = if caller.app_data_ref::<Images>().is_some() {
        caller
    } else {
        owner
    };
    if let Some(mut i) = target.app_data_mut::<Images>() {
        i.0.extend(new.unwrap_or_default());
    }
    if let (Some(m), Some(t)) = (&mine, &theirs) {
        // A question to the user may have pushed the deadline back.
        let now = t.lock().unwrap().clone();
        *m.lock().unwrap() = now;
        *t.lock().unwrap() = saved.flatten();
    }
    res?.into_iter().map(|v| copy(owner, caller, v)).collect()
}
