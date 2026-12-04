//! `/models`: listing the models of the providers, and checking a model change
//! (`/models {provider, model, effort}`).

use crate::state::Core;
use crate::store::Store;
use crate::types::{Event, Provider};
use anyhow::{Result, bail, ensure};
use serde_json::Value;

/// The fields of a model change, in its order.
const MODEL: [&str; 3] = ["provider", "model", "effort"];

impl Core {
    /// `/models`: fetch the models of every provider in the background.
    pub(super) fn models(&self, id: Value, jobs: &mut tokio::task::JoinSet<()>) {
        let (client, store, tx) = (self.client.clone(), self.store.clone(), self.tx.clone());
        jobs.spawn(async move {
            let res = match providers(&store) {
                Err(e) => Err(e),
                Ok(p) => {
                    let (models, errors) = client.all_models(p).await;
                    if models.is_empty() && !errors.is_empty() {
                        Err(anyhow::anyhow!(errors.join("; ")))
                    } else {
                        for error in errors {
                            tx.send(Event::Error { error }).ok();
                        }
                        Ok(serde_json::json!(models))
                    }
                }
            };
            tx.send(Event::result(id, res)).ok();
        });
    }
}

/// The providers; an error if there are none.
pub fn providers(store: &Store) -> Result<Vec<Provider>> {
    let p = store.providers()?;
    ensure!(!p.is_empty(), "no providers: add one with /providers");
    Ok(p)
}

/// `/models {provider, model, effort}`: the change, each field optional (empty keeps it).
pub fn model_args(args: &Value) -> Result<[String; 3]> {
    let Value::Object(map) = args else {
        bail!("/models: expected {{provider, model, effort}}, got {args}");
    };
    if let Some(k) = map.keys().find(|k| !MODEL.contains(&k.as_str())) {
        bail!("/models: unknown field {k:?} (one of provider, model, effort)");
    }
    let mut change: [String; 3] = Default::default();
    for (field, key) in change.iter_mut().zip(MODEL) {
        *field = match &map.get(key) {
            None | Some(Value::Null) => String::new(),
            Some(Value::String(s)) => s.clone(),
            Some(v) => bail!("/models: {key} must be a string, got {v}"),
        };
    }
    Ok(change)
}
