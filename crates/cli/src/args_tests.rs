//! Tests for the command line parser.

use super::{Cmd, parse};

fn run(argv: &[&str]) -> (tuse_core::config::CoreOptions, bool) {
    match parse(argv.iter().map(|s| s.to_string())).unwrap() {
        Cmd::Run { args, headless } => (args, headless),
        _ => panic!("expected a run"),
    }
}

fn error(argv: &[&str]) -> String {
    match parse(argv.iter().map(|s| s.to_string())) {
        Err(e) => e.to_string(),
        Ok(_) => panic!("expected an error"),
    }
}

#[test]
fn no_client_runs_the_tui() {
    let (args, headless) = run(&[]);
    assert_eq!((args.mode.as_str(), headless), ("tui", false));
    assert_eq!(run(&["rpc"]).0.mode, "headless");
    let (args, headless) = run(&["rpc", "--mode=tui"]);
    assert_eq!((args.mode.as_str(), headless), ("tui", true));
}

#[test]
fn reads_both_value_forms() {
    let (args, _) = run(&["--mode", "review", "--db=/tmp/a.db", "--config", "x.lua"]);
    assert_eq!(args.mode, "review");
    assert_eq!(args.db.as_deref(), Some("/tmp/a.db"));
    assert_eq!(args.config.as_deref(), Some("x.lua"));
}

#[test]
fn rejects_bad_arguments() {
    assert!(error(&["--nope"]).contains("unknown argument"));
    assert!(error(&["--mode"]).contains("--mode needs a value"));
    assert!(error(&["--client="]).contains("unknown argument"));
}

#[test]
fn version_wins() {
    let cmd = parse(["--mode", "x", "-V"].map(String::from)).unwrap();
    assert!(matches!(cmd, Cmd::Version));
}

#[test]
fn help_and_update() {
    let cmd = |argv: &[&str]| parse(argv.iter().map(|s| s.to_string())).unwrap();
    assert!(matches!(cmd(&["--db", "x", "--help"]), Cmd::Help));
    assert!(matches!(cmd(&["update"]), Cmd::Update));
    assert!(error(&["--db", "x", "update"]).contains("unknown argument"));
}
