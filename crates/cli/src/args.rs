//! Parse the transport subcommand and startup options.

use anyhow::{Context, Result, bail};
use tuse_core::config::CoreOptions;

pub const USAGE: &str = "usage: tuse [rpc] [--mode NAME] [--db PATH] [--config PATH] [--load PATH]
       tuse update | --version | --help

rpc selects JSON-RPC over stdio. --mode only changes the Lua profile.";

pub enum Cmd {
    Version,
    Help,
    Update,
    Run { args: CoreOptions, headless: bool },
}

pub fn parse(argv: impl IntoIterator<Item = String>) -> Result<Cmd> {
    let mut args = CoreOptions::default();
    let mut mode = None;
    let mut load = None;
    let mut it = argv.into_iter().peekable();
    if it.peek().is_some_and(|a| a == "update") {
        return Ok(Cmd::Update);
    }
    let headless = it.next_if(|a| a == "rpc").is_some();
    while let Some(arg) = it.next() {
        match arg.as_str() {
            "--version" | "-V" | "version" => return Ok(Cmd::Version),
            "--help" | "-h" | "help" => return Ok(Cmd::Help),
            _ => {}
        }
        let (flag, inline) = match arg.split_once('=') {
            Some((f, v)) => (f.to_string(), Some(v.to_string())),
            None => (arg, None),
        };
        let slot = match flag.as_str() {
            "--load" => &mut load,
            "--mode" => &mut mode,
            "--db" => &mut args.db,
            "--config" => &mut args.config,
            _ => bail!("unknown argument {flag:?} (see tuse --help)"),
        };
        let Some(value) = inline.or_else(|| it.next()) else {
            bail!("{flag} needs a value (see tuse --help)");
        };
        anyhow::ensure!(!value.is_empty(), "{flag} needs a value");
        *slot = Some(value);
    }
    args.mode = mode.unwrap_or_else(|| if headless { "headless" } else { "tui" }.into());
    args.load = load
        .map(|p| std::fs::read_to_string(&p).with_context(|| format!("--load {p}")))
        .transpose()?;
    Ok(Cmd::Run { args, headless })
}

#[cfg(test)]
#[path = "args_tests.rs"]
mod tests;
