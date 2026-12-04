//! Model listing: `GET {base_url}/models` of a provider (both protocols list `data[].id`).

use super::Client;
use crate::types::{ModelInfo, Protocol, Provider};
use anyhow::{Result, bail};
use serde_json::Value;

impl Client {
    /// The models of every provider in `providers`, and the errors of those that failed.
    pub async fn all_models(&self, providers: Vec<Provider>) -> (Vec<ModelInfo>, Vec<String>) {
        let (mut models, mut errors) = (vec![], vec![]);
        for p in providers {
            match self.models(&p).await {
                Ok(ids) => models.extend(ids.into_iter().map(|id| ModelInfo {
                    provider: p.name.clone(),
                    id,
                })),
                Err(e) => errors.push(e.to_string()),
            }
        }
        (models, errors)
    }

    /// Ids of the models served by `p`, sorted.
    pub async fn models(&self, p: &Provider) -> Result<Vec<String>> {
        let path = match p.protocol {
            Protocol::Openai => "models",
            Protocol::Anthropic => "models?limit=1000",
        };
        let resp = self.request(p, reqwest::Method::GET, path).send().await?;
        if !resp.status().is_success() {
            bail!("{}: {}: {}", p.name, resp.status(), resp.text().await?);
        }
        let v: Value = resp.json().await?;
        let data = v["data"].as_array().into_iter().flatten();
        let mut ids: Vec<String> = data
            .filter_map(|m| m["id"].as_str().map(Into::into))
            .collect();
        ids.sort();
        Ok(ids)
    }
}
