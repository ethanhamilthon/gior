//! Startup options, resolved once. No process environment is changed.
use anyhow::{Context, ensure};
use std::path::PathBuf;

pub const BASE_PROMPT: &str = include_str!("../system.md");
#[derive(Clone, Debug, Default)]
pub struct CoreOptions {
    pub mode: String,
    pub db: Option<String>,
    pub config: Option<String>,
    pub load: Option<String>,
}
#[derive(Clone, Debug, Default)]
pub struct Config {
    pub mode: String,
    pub db_path: String,
    pub config_path: Option<PathBuf>,
    pub load: Option<String>,
}
impl Config {
    pub fn new(opts: CoreOptions) -> anyhow::Result<Self> {
        let home = |rel: &str| std::env::home_dir().map(|h| h.join(rel));
        let given = opts.config.map(PathBuf::from);
        if let Some(p) = &given {
            ensure!(p.is_file(), "--config {} is not a file", p.display());
        }
        let db_path = opts
            .db
            .or_else(|| home(".tuse/main.db").map(|p| p.display().to_string()))
            .context("cannot find home directory (set --db)")?;
        Ok(Self {
            mode: opts.mode,
            config_path: given.or_else(|| home(".tuse/init.lua")),
            db_path,
            load: opts.load,
        })
    }
}
