//! `fs.grep`: regex search over files, respecting `.gitignore`, with globs and context lines.

use super::{err, opt};
use mlua::{Lua, Table, Value};

fn strings(v: Value, what: &str) -> mlua::Result<Vec<String>> {
    match v {
        Value::Nil => Ok(vec![]),
        Value::String(s) => Ok(vec![s.to_str()?.to_string()]),
        Value::Table(t) => t.sequence_values::<String>().collect(),
        _ => Err(err(format!("{what} must be a string or a list of strings"))),
    }
}

pub(super) fn grep(_: &Lua, (pattern, o): (String, Option<Table>)) -> mlua::Result<String> {
    let paths = strings(opt(&o, "path", Value::Nil)?, "path")?;
    let paths = if paths.is_empty() {
        vec![".".to_string()]
    } else {
        paths
    };
    let globs = strings(opt(&o, "glob", Value::Nil)?, "glob")?;
    let literal = opt(&o, "literal", false)?;
    let context = opt(&o, "context", 0usize)?;
    let limit = opt(&o, "limit", 100usize)?;
    let pat = if literal {
        regex::escape(&pattern)
    } else {
        pattern
    };
    let re = regex::RegexBuilder::new(&pat)
        .case_insensitive(opt(&o, "ignore_case", false)?)
        .build()
        .map_err(|e| err(e.to_string()))?;

    let mut walk = ignore::WalkBuilder::new(&paths[0]);
    for p in &paths[1..] {
        walk.add(p);
    }
    if !globs.is_empty() {
        let mut ov = ignore::overrides::OverrideBuilder::new(".");
        for g in &globs {
            ov.add(g).map_err(|e| err(e.to_string()))?;
        }
        walk.overrides(ov.build().map_err(|e| err(e.to_string()))?);
    }
    walk.sort_by_file_path(|a, b| a.cmp(b));

    let mut out: Vec<String> = vec![];
    let mut found = 0;
    'files: for entry in walk.build() {
        let Ok(entry) = entry else { continue };
        if !entry.file_type().is_some_and(|t| t.is_file()) {
            continue;
        }
        let path = entry.path();
        let Ok(text) = std::fs::read_to_string(path) else {
            continue;
        };
        let name = path
            .strip_prefix("./")
            .unwrap_or(path)
            .display()
            .to_string();
        let lines: Vec<&str> = text.lines().collect();
        let mut last: Option<usize> = None; // last printed line index
        for (i, line) in lines.iter().enumerate() {
            if !re.is_match(line) {
                continue;
            }
            if found == limit {
                out.push(format!("[limit of {limit} matches reached]"));
                break 'files;
            }
            found += 1;
            let from = i.saturating_sub(context).max(last.map_or(0, |l| l + 1));
            if context > 0 && last.is_some_and(|l| from > l + 1) {
                out.push("--".into());
            }
            for (j, l) in lines.iter().enumerate().take(i + context + 1).skip(from) {
                let sep = if re.is_match(l) || j == i { ':' } else { '-' };
                out.push(format!("{name}{sep}{}{sep} {l}", j + 1));
            }
            last = Some((i + context).min(lines.len() - 1));
        }
        if context > 0 && last.is_some() {
            out.push("--".into());
        }
    }
    if out.last().is_some_and(|l| l == "--") {
        out.pop();
    }
    Ok(out.join("\n"))
}
