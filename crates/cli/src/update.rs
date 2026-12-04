//! `tuse update`: run the install script for the latest release over this binary, if
//! that release is newer.

use anyhow::{Context, Result, ensure};
use std::process::Command;

const REPO: &str = "ethanhamilthon/tuse";

pub fn run() -> Result<()> {
    let exe = std::env::current_exe()?.canonicalize()?;
    let dir = exe.parent().context("no folder for the tuse binary")?;
    let current = format!("v{}", env!("CARGO_PKG_VERSION"));
    let latest = latest().context("cannot find the latest release")?;
    if !newer(&latest, &current) {
        println!("tuse {current} is up to date (latest release: {latest})");
        return Ok(());
    }
    println!("Updating tuse {current} -> {latest}");
    // Fetch first: in `curl | sh` a failed download would still exit with 0.
    let url = format!("https://raw.githubusercontent.com/{REPO}/main/install.sh");
    let script = format!("script=$(curl -fsSL {url}) && sh -c \"$script\"");
    let status = Command::new("sh")
        .args(["-c", &script])
        .env("TUSE_INSTALL_DIR", dir)
        .env("TUSE_VERSION", &latest)
        .env("TUSE_NO_CONFIG", "1")
        .status()?;
    ensure!(status.success(), "update failed");
    Ok(())
}

/// The tag of the latest release: where `releases/latest` redirects to.
fn latest() -> Result<String> {
    let url = format!("https://github.com/{REPO}/releases/latest");
    let out = Command::new("curl")
        .args(["-fsSLo", "/dev/null", "-w", "%{url_effective}", &url])
        .output()?;
    ensure!(out.status.success(), "curl failed");
    let url = String::from_utf8(out.stdout)?;
    let tag = url.rsplit_once("/tag/").map(|(_, t)| t.trim().to_string());
    tag.filter(|t| !t.is_empty()).context("no release yet")
}

/// Whether tag `a` (`v1.2.3`) is a later version than `b`.
fn newer(a: &str, b: &str) -> bool {
    let parts = |v: &str| -> Vec<u64> {
        let v = v.trim_start_matches('v');
        v.split('.').map(|p| p.parse().unwrap_or(0)).collect()
    };
    parts(a) > parts(b)
}

#[cfg(test)]
mod tests {
    #[test]
    fn compares_versions() {
        assert!(super::newer("v0.17.1", "v0.17.0"));
        assert!(super::newer("v0.18.0", "v0.17.9"));
        assert!(super::newer("v1.0.0", "v0.99.0"));
        assert!(!super::newer("v0.15.1", "v0.17.0"));
        assert!(!super::newer("v0.17.0", "v0.17.0"));
    }
}
