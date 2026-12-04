//! `fs.read` of an image: attaches it (as a data URL) to the tool output for the model.

use super::err;
use mlua::Lua;
use std::path::Path;

/// The smallest limit of the APIs (Anthropic takes up to 5 MB per image).
const MAX_IMAGE: usize = 5 << 20;

/// MIME type of an image file, by extension.
pub(super) fn mime(path: &str) -> Option<&'static str> {
    let ext = Path::new(path).extension()?.to_str()?.to_ascii_lowercase();
    Some(match ext.as_str() {
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "gif" => "image/gif",
        "webp" => "image/webp",
        _ => return None,
    })
}

/// Attach an image to the tool output so the model can see it.
pub(super) fn read(lua: &Lua, path: &str, mime: &str) -> mlua::Result<String> {
    use base64::Engine;
    let bytes = std::fs::read(path).map_err(|e| err(format!("{path}: {e}")))?;
    if bytes.len() > MAX_IMAGE {
        return Err(err(format!(
            "{path}: image too large ({} bytes, at most 5 MB): scale it down first",
            bytes.len()
        )));
    }
    let Some(mut images) = lua.app_data_mut::<super::Images>() else {
        return Err(err(format!(
            "{path}: images can only be viewed by the agent"
        )));
    };
    let data = base64::engine::general_purpose::STANDARD.encode(&bytes);
    images.0.push(format!("data:{mime};base64,{data}"));
    Ok(format!(
        "[image {path} ({mime}, {} bytes) attached]",
        bytes.len()
    ))
}
