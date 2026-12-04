//! Bare names search the working tree. A directory prefix browses just that directory
//! (never recursively scan `/` or the user's home). Keep the spelling for insertion.
use std::path::Path;

const LIMIT: usize = 20_000;

pub(crate) fn prefix(query: &str) -> &str {
    query.rfind('/').map_or("", |i| &query[..=i])
}

pub(crate) fn list(root: &Path, prefix: &str) -> Vec<String> {
    let mut files: Vec<_> = if prefix.is_empty() {
        ignore::WalkBuilder::new(root)
            .standard_filters(false)
            .filter_entry(|e| e.file_name() != ".git")
            .build()
            .flatten()
            .filter(|e| e.file_type().is_some_and(|t| t.is_file()))
            .filter_map(|e| Some(e.path().strip_prefix(root).ok()?.display().to_string()))
            .take(LIMIT)
            .collect()
    } else {
        let dir = match prefix.strip_prefix("~/") {
            Some(rest) => std::env::home_dir().map(|h| h.join(rest)),
            None => Some(root.join(prefix)),
        };
        dir.and_then(|d| d.read_dir().ok())
            .into_iter()
            .flatten()
            .flatten()
            .filter_map(|e| {
                let path = e.path();
                let suffix = if path.is_dir() {
                    "/"
                } else if path.is_file() {
                    ""
                } else {
                    return None;
                };
                Some(format!("{prefix}{}{suffix}", e.file_name().to_str()?))
            })
            .take(LIMIT)
            .collect()
    };
    files.sort();
    files
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ignored_files_and_explicit_directories() {
        let root = std::env::temp_dir().join(format!("tuse-files-{}", std::process::id()));
        std::fs::create_dir_all(root.join(".git")).unwrap();
        std::fs::create_dir_all(root.join(".hidden")).unwrap();
        std::fs::write(root.join(".gitignore"), ".hidden/\n").unwrap();
        std::fs::write(root.join(".hidden/log"), "").unwrap();
        assert!(list(&root, "").contains(&".hidden/log".into()));
        for prefix in [
            "./.hidden/".to_string(),
            format!("{}/.hidden/", root.display()),
            ".hidden/../.hidden/".into(),
        ] {
            assert_eq!(list(&root, &prefix), [format!("{prefix}log")]);
        }
        std::fs::remove_dir_all(root).unwrap();
    }
}
