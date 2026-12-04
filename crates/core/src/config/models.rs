//! `t.models()`: the models of every provider, as `{provider, id}` tables. It
//! blocks until every provider answers; it fails only if none gives a model.

use super::proxy::err;
use crate::types::{EFFORTS, Message, ModelInfo, Session};
use crate::{api::Client, store::Store};
use anyhow::{Context, Result, bail, ensure};
use mlua::{Lua, LuaSerdeExt, Value};

pub(super) fn models(lua: &Lua, _: ()) -> mlua::Result<Value> {
    // Its own thread and runtime: the config VM may run inside the core's runtime or not.
    lua.to_value(&blocking(fetch)?)
}

fn blocking<T: Send + 'static>(f: impl FnOnce() -> Result<T> + Send + 'static) -> mlua::Result<T> {
    std::thread::spawn(f)
        .join()
        .map_err(|_| err("model request panicked"))?
        .map_err(err)
}

fn runtime() -> std::io::Result<tokio::runtime::Runtime> {
    tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
}

fn fetch() -> Result<Vec<ModelInfo>> {
    let providers = crate::requests::providers(&Store::configured()?)?;
    let rt = runtime()?;
    let (models, errors) = rt.block_on(Client::new(vec![]).all_models(providers));
    if models.is_empty() && !errors.is_empty() {
        bail!("t.models: {}", errors.join("; "));
    }
    Ok(models)
}
/// A single isolated provider request; never enters the agent's tool loop.
pub(super) fn llm(
    _: &Lua,
    (name, model, effort, prompt): (String, String, String, String),
) -> mlua::Result<String> {
    blocking(move || {
        ensure!(
            EFFORTS.contains(&effort.as_str()),
            "unknown effort {effort:?}"
        );
        let provider = Store::configured()?
            .provider(&name)?
            .with_context(|| format!("unknown provider {name:?}"))?;
        let mut session = Session {
            model,
            effort,
            messages: vec![Message::User(prompt)],
            ..Default::default()
        };
        runtime()?
            .block_on(async {
                Client::new(vec![])
                    .run(&provider, &mut session, &mut |_| {})
                    .await
            })
            .map_err(|e| anyhow::anyhow!(e.message))?;
        Ok(session
            .messages
            .into_iter()
            .filter_map(|m| match m {
                Message::Agent(text) => Some(text),
                _ => None,
            })
            .collect())
    })
}
