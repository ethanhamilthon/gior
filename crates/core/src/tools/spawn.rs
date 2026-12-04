//! Background `sh` tasks: `sh(cmd, {spawn = true})` and calls past their timeout. A
//! monitor thread waits for each; when one ends by itself, its output goes to its session
//! as a user message `<spawn ...>`. `spawn.list/get/kill` let Lua inspect them.

use super::proc::{Output, Proc, text};
use mlua::{Lua, Table};
use std::sync::Mutex;
use std::time::{Duration, Instant};
use tokio::sync::mpsc::UnboundedSender;

/// The session of an agent VM (app data); the config VM has none and sees every task.
pub struct SessionId(pub i64);

/// A finished task's message for session `.0` (0: whatever session is current).
pub type Notice = (i64, String);

struct Task {
    cmd: String,
    session: i64,
    pid: u32,
    started: Instant,
    /// `running`, `done` or `killed`.
    status: &'static str,
    code: Option<i32>,
    worked: Option<Duration>,
    out: Output,
}

/// The tasks; a task's id is its index + 1.
static TASKS: Mutex<Vec<Task>> = Mutex::new(Vec::new());
static NOTIFY: Mutex<Option<UnboundedSender<Notice>>> = Mutex::new(None);

pub fn attach(tx: UnboundedSender<Notice>) {
    *NOTIFY.lock().unwrap() = Some(tx);
}

pub fn session(lua: &Lua) -> i64 {
    lua.app_data_ref::<SessionId>().map_or(0, |s| s.0)
}

/// Run `p` in the background from now on; its task id.
pub fn adopt(p: Proc, cmd: String, session: i64, started: Instant) -> u64 {
    let mut tasks = TASKS.lock().unwrap();
    let (pid, out, status) = (p.pid(), p.out.clone(), "running");
    let (code, worked) = (None, None);
    tasks.push(Task {
        cmd,
        session,
        pid,
        started,
        status,
        code,
        worked,
        out,
    });
    let id = tasks.len() as u64;
    std::thread::spawn(move || watch(p, id));
    id
}

fn watch(mut p: Proc, id: u64) {
    while !p.exited() {
        std::thread::sleep(Duration::from_millis(50));
    }
    let mut tasks = TASKS.lock().unwrap();
    let t = &mut tasks[id as usize - 1];
    (t.code, t.worked) = (p.reap(), Some(t.started.elapsed()));
    if t.status == "killed" {
        return;
    }
    t.status = "done";
    let cmd = t.cmd.replace('&', "&amp;").replace('"', "&quot;");
    let code = t.code.map_or("?".into(), |c| c.to_string());
    let (session, secs) = (t.session, t.started.elapsed().as_secs());
    drop(tasks);
    let out = super::truncate(p.collect());
    let attrs = format!("id=\"{id}\" cmd=\"{cmd}\" worked=\"{secs}s\" code=\"{code}\"");
    let msg = format!("<spawn {attrs}>\n{}\n</spawn>", out.trim_end());
    if let Some(tx) = NOTIFY.lock().unwrap().as_ref() {
        tx.send((session, msg)).ok();
    }
}

/// Whether session `s` (0: any) sees task `t`.
fn sees(s: i64, t: &Task) -> bool {
    s == 0 || t.session == s
}

/// Kill the running tasks `f` picks (by id and task); whether there were any.
fn kill_where(f: impl Fn(u64, &Task) -> bool) -> bool {
    let mut any = false;
    for (i, t) in TASKS.lock().unwrap().iter_mut().enumerate() {
        if t.status == "running" && f(i as u64 + 1, t) {
            t.status = "killed";
            unsafe { libc::kill(-(t.pid as i32), libc::SIGKILL) };
            any = true;
        }
    }
    any
}

/// Kill the running tasks of session `s` (0: all).
pub fn kill_session(s: i64) {
    kill_where(|_, t| sees(s, t));
}

/// Ids of the tasks session `s` sees, only the running ones if `running`.
pub fn ids(s: i64, running: bool) -> Vec<u64> {
    let tasks = TASKS.lock().unwrap();
    let ids = tasks.iter().enumerate().filter(|(_, t)| sees(s, t));
    let ids = ids.filter(|(_, t)| !running || t.status == "running");
    ids.map(|(i, _)| i as u64 + 1).collect()
}

/// The `spawn` table: `list() -> ids`, `get(id) -> {status, stdout, cmd, code, worked}`,
/// `kill(id) -> whether it was running`.
pub fn table(lua: &Lua) -> mlua::Result<Table> {
    let t = lua.create_table()?;
    let list = |lua: &Lua, ()| lua.create_sequence_from(ids(session(lua), false));
    t.set("list", lua.create_function(list)?)?;
    t.set("get", lua.create_function(get)?)?;
    let kill = |lua: &Lua, id: u64| Ok(kill_where(|i, t| i == id && sees(session(lua), t)));
    t.set("kill", lua.create_function(kill)?)?;
    Ok(t)
}

fn get(lua: &Lua, id: usize) -> mlua::Result<Option<Table>> {
    let tasks = TASKS.lock().unwrap();
    let task = id.checked_sub(1).and_then(|i| tasks.get(i));
    let Some(task) = task.filter(|t| sees(session(lua), t)) else {
        return Ok(None);
    };
    let worked = task.worked.unwrap_or_else(|| task.started.elapsed());
    let t = lua.create_table()?;
    t.set("status", task.status)?;
    t.set("stdout", text(&task.out))?;
    t.set("cmd", task.cmd.as_str())?;
    t.set("code", task.code)?;
    t.set("worked", worked.as_secs_f64())?;
    Ok(Some(t))
}
