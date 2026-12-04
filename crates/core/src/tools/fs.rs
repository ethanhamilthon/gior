//! File helpers for the Lua VM: `fs.read`, `fs.write`, `fs.append`, `fs.delete`, `fs.edit`.
//! Every change returns a human-readable summary with a unified diff. Reading an image
//! attaches it to the tool output for the model.

use super::{err, opt};
use mlua::{Lua, Table};
use similar::TextDiff;
use std::path::Path;

fn read_text(path: &str) -> mlua::Result<String> {
    let bytes = std::fs::read(path).map_err(|e| err(format!("{path}: {e}")))?;
    String::from_utf8(bytes).map_err(|_| err(format!("{path}: not a UTF-8 text file")))
}

fn write_text(path: &str, text: &str) -> mlua::Result<()> {
    if let Some(dir) = Path::new(path)
        .parent()
        .filter(|d| !d.as_os_str().is_empty())
    {
        std::fs::create_dir_all(dir).map_err(|e| err(format!("{}: {e}", dir.display())))?;
    }
    std::fs::write(path, text).map_err(|e| err(format!("{path}: {e}")))
}

fn line_count(s: &str) -> usize {
    s.lines().count()
}

/// Human-readable summary of a file change, with a unified diff for updates.
fn diff(path: &str, old: Option<&str>, new: Option<&str>) -> String {
    match (old, new) {
        (None, Some(n)) => format!("created {path} ({} lines)", line_count(n)),
        (Some(o), None) => format!("deleted {path} ({} lines)", line_count(o)),
        (Some(o), Some(n)) if o == n => format!("{path}: no changes"),
        (Some(o), Some(n)) => {
            let d = TextDiff::from_lines(o, n);
            let body = d
                .unified_diff()
                .context_radius(3)
                .header(&format!("a/{path}"), &format!("b/{path}"))
                .to_string();
            format!("updated {path}\n{}", body.trim_end())
        }
        (None, None) => String::new(),
    }
}

pub(super) fn read(lua: &Lua, (path, o): (String, Option<Table>)) -> mlua::Result<String> {
    if let Some(mime) = super::image::mime(&path) {
        return super::image::read(lua, &path, mime);
    }
    let text = read_text(&path)?;
    if !opt(&o, "lines", false)? {
        return Ok(text);
    }
    let offset = opt(&o, "offset", 1usize)?.max(1);
    let limit = opt(&o, "limit", 2000usize)?;
    let lines: Vec<&str> = text.lines().collect();
    let total = lines.len();
    let end = (offset - 1 + limit).min(total);
    let mut out = String::new();
    for (i, l) in lines.iter().enumerate().take(end).skip(offset - 1) {
        out += &format!("{:>6}\t{l}\n", i + 1);
    }
    if end < total {
        out += &format!(
            "[lines {offset}-{end} of {total}; continue with offset={}]\n",
            end + 1
        );
    }
    Ok(out)
}

pub(super) fn write(_: &Lua, (path, content): (String, String)) -> mlua::Result<String> {
    let old = std::fs::read_to_string(&path).ok();
    write_text(&path, &content)?;
    Ok(diff(&path, old.as_deref(), Some(&content)))
}

pub(super) fn append(_: &Lua, (path, text): (String, String)) -> mlua::Result<String> {
    let old = std::fs::read_to_string(&path).ok();
    let new = format!("{}{text}", old.as_deref().unwrap_or_default());
    write_text(&path, &new)?;
    Ok(diff(&path, old.as_deref(), Some(&new)))
}

pub(super) fn delete(_: &Lua, path: String) -> mlua::Result<String> {
    if Path::new(&path).is_dir() {
        return Err(err(format!(
            "{path}: is a directory (fs.delete removes files only)"
        )));
    }
    let old = read_text(&path).unwrap_or_default();
    std::fs::remove_file(&path).map_err(|e| err(format!("{path}: {e}")))?;
    Ok(diff(&path, Some(&old), None))
}

pub(super) fn edit(
    _: &Lua,
    (path, old, new, o): (String, String, String, Option<Table>),
) -> mlua::Result<String> {
    if old.is_empty() {
        return Err(err("fs.edit: old text must not be empty"));
    }
    let text = read_text(&path)?;
    let all = opt(&o, "all", false)?;
    let n = text.matches(&old).count();
    let updated = match n {
        0 => return Err(err(format!("{path}: old text not found"))),
        1 => text.replacen(&old, &new, 1),
        _ if all => text.replace(&old, &new),
        _ => {
            return Err(err(format!(
                "{path}: old text matches {n} times; make it unique or pass {{all=true}}"
            )));
        }
    };
    write_text(&path, &updated)?;
    Ok(diff(&path, Some(&text), Some(&updated)))
}
