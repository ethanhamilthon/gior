//! The clipboard for Ctrl+V (and Cmd+V or an empty paste, where the terminal passes them
//! on): a copied file gives its own path, raw image data (a screenshot) is saved to a temp
//! PNG and gives that path, anything else is pasted as text.

use std::path::PathBuf;
use std::process::{Command, Stdio};

/// A path for the image (or file) in the clipboard, if there is one.
pub(crate) fn image_path() -> Option<String> {
    let file = temp_png();
    let path = if cfg!(target_os = "macos") {
        mac_file().or_else(|| mac_png(&file))
    } else {
        linux_png(&file)
    };
    path.filter(|p| !p.is_empty())
}

/// The clipboard text, if any.
pub(crate) fn text() -> Option<String> {
    let out = if cfg!(target_os = "macos") {
        run_raw("pbpaste", &[])
    } else if std::env::var_os("WAYLAND_DISPLAY").is_some() {
        run_raw("wl-paste", &["--no-newline"])
    } else {
        run_raw("xclip", &["-selection", "clipboard", "-o"])
    };
    out.filter(|s| !s.is_empty())
}

fn temp_png() -> PathBuf {
    let ms = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map_or(0, |d| d.as_millis());
    std::env::temp_dir().join(format!("tuse-clip-{ms}.png"))
}

/// stdout of a command when it succeeds, trimmed.
fn run(cmd: &str, args: &[&str]) -> Option<String> {
    run_raw(cmd, args).map(|s| s.trim().to_string())
}

/// stdout of a command when it succeeds.
fn run_raw(cmd: &str, args: &[&str]) -> Option<String> {
    let out = Command::new(cmd)
        .args(args)
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .ok()?;
    out.status
        .success()
        .then(|| String::from_utf8_lossy(&out.stdout).into_owned())
}

/// A file copied in Finder.
fn mac_file() -> Option<String> {
    run(
        "osascript",
        &["-e", "POSIX path of (the clipboard as «class furl»)"],
    )
}

/// Image data (a screenshot), written as PNG.
fn mac_png(file: &PathBuf) -> Option<String> {
    let path = file.to_str()?;
    let script = format!(
        "set f to open for access POSIX file \"{path}\" with write permission\n\
         try\nwrite (the clipboard as «class PNGf») to f\non error e\n\
         close access f\nerror e\nend try\nclose access f"
    );
    let ok = run("osascript", &["-e", &script]).is_some();
    saved(file, ok)
}

/// Wayland (`wl-paste`) or X11 (`xclip`).
fn linux_png(file: &PathBuf) -> Option<String> {
    let wayland = std::env::var_os("WAYLAND_DISPLAY").is_some();
    let (cmd, list, get): (_, &[&str], &[&str]) = if wayland {
        ("wl-paste", &["--list-types"], &["-t", "image/png"])
    } else {
        let sel = ["-selection", "clipboard"];
        (
            "xclip",
            &[sel[0], sel[1], "-t", "TARGETS", "-o"],
            &[sel[0], sel[1], "-t", "image/png", "-o"],
        )
    };
    if !run(cmd, list)?.lines().any(|t| t.trim() == "image/png") {
        return None;
    }
    let out = Command::new(cmd)
        .args(get)
        .stderr(Stdio::null())
        .output()
        .ok()?;
    let ok = out.status.success() && std::fs::write(file, &out.stdout).is_ok();
    saved(file, ok)
}

/// The path of a written non-empty file; anything else is removed.
fn saved(file: &PathBuf, ok: bool) -> Option<String> {
    let size = std::fs::metadata(file).map_or(0, |m| m.len());
    if ok && size > 0 {
        return file.to_str().map(String::from);
    }
    std::fs::remove_file(file).ok();
    None
}
