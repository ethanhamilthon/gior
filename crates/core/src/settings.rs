//! Store tables besides sessions: providers (`/providers`, `t.provider`) and settings,
//! where the default model for new sessions is kept.

use crate::store::Store;
use crate::types::{Protocol, Provider};
use anyhow::{Result, anyhow, bail, ensure};
use rusqlite::{OptionalExtension, params};
use serde_json::Value;

/// Provider `name` from `{base_url, api_key?, protocol?, headers?}`; `protocol` is
/// `openai` (the default) or `anthropic`, `headers` a table of extra HTTP headers.
pub fn parse_provider(name: &str, v: &Value) -> Result<Provider> {
    let field = |k: &str| match v.get(k) {
        None | Some(Value::Null) => Ok(None),
        Some(Value::String(s)) => Ok(Some(s.trim().to_string()).filter(|s| !s.is_empty())),
        Some(v) => bail!("{k} must be a string, got {v}"),
    };
    ensure!(
        !name.is_empty() && !name.contains(char::is_whitespace),
        "provider name must be one word, got {name:?}"
    );
    let base_url = field("base_url")?.unwrap_or_default();
    ensure!(
        base_url.starts_with("http"),
        "base_url must start with http"
    );
    let protocol = match field("protocol")? {
        None => Protocol::default(),
        Some(s) => Protocol::parse(&s)
            .ok_or_else(|| anyhow!("unknown protocol {s} (openai or anthropic)"))?,
    };
    let headers = match v.get("headers") {
        // An empty Lua table comes as an empty array.
        None | Some(Value::Null) => Default::default(),
        Some(Value::Array(a)) if a.is_empty() => Default::default(),
        Some(h) => serde_json::from_value(h.clone())
            .map_err(|_| anyhow!("headers must be a table of strings"))?,
    };
    Ok(Provider {
        name: name.into(),
        base_url,
        api_key: field("api_key")?.unwrap_or_default(),
        protocol,
        headers,
    })
}

impl Store {
    /// Add a provider, replacing one with the same name.
    pub fn add_provider(&self, p: &Provider) -> Result<()> {
        let headers = serde_json::to_string(&p.headers)?;
        self.0.lock().unwrap().execute(
            "INSERT OR REPLACE INTO providers (name, base_url, api_key, protocol, headers)
             VALUES (?, ?, ?, ?, ?)",
            params![p.name, p.base_url, p.api_key, p.protocol.as_str(), headers],
        )?;
        Ok(())
    }

    pub fn remove_provider(&self, name: &str) -> Result<()> {
        let conn = self.0.lock().unwrap();
        conn.execute("DELETE FROM providers WHERE name = ?", [name])?;
        Ok(())
    }

    pub fn providers(&self) -> Result<Vec<Provider>> {
        let conn = self.0.lock().unwrap();
        let sql = "SELECT name, base_url, api_key, protocol, headers FROM providers ORDER BY name";
        let mut q = conn.prepare(sql)?;
        let rows = q.query_map([], |r| {
            let (protocol, headers): (String, String) = (r.get(3)?, r.get(4)?);
            Ok(Provider {
                name: r.get(0)?,
                base_url: r.get(1)?,
                api_key: r.get(2)?,
                protocol: Protocol::parse(&protocol).unwrap_or_default(),
                headers: serde_json::from_str(&headers).unwrap_or_default(),
            })
        })?;
        Ok(rows.collect::<Result<_, _>>()?)
    }

    pub fn provider(&self, name: &str) -> Result<Option<Provider>> {
        Ok(self.providers()?.into_iter().find(|p| p.name == name))
    }

    /// Default (provider, model, effort) for new sessions; empty strings if unset.
    pub fn defaults(&self) -> Result<[String; 3]> {
        let conn = self.0.lock().unwrap();
        let get = |key: &str| -> Result<String> {
            let q = "SELECT value FROM settings WHERE key = ?";
            let v: Option<String> = conn.query_row(q, [key], |r| r.get(0)).optional()?;
            Ok(v.unwrap_or_default())
        };
        Ok([get("provider")?, get("model")?, get("effort")?])
    }

    /// Set the model of session `id`; it also becomes the default.
    pub fn set_model(&self, id: i64, provider: &str, model: &str, effort: &str) -> Result<()> {
        let conn = self.0.lock().unwrap();
        conn.execute(
            "UPDATE sessions SET model = ?, effort = ? WHERE id = ?",
            params![model, effort, id],
        )?;
        for (k, v) in [("provider", provider), ("model", model), ("effort", effort)] {
            conn.execute("INSERT OR REPLACE INTO settings VALUES (?, ?)", [k, v])?;
        }
        Ok(())
    }
}
