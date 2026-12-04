//! Tests for parsing streaming tool call arguments.

use crate::types::ToolCall;

#[test]
fn partial_args_give_growing_code() {
    let code = "local s = \"a\\\"b\" -- é\nprint('\\u{41}', [[x\ny]])\n\tend";
    let args = serde_json::json!({ "code": code }).to_string();
    let mut last = 0;
    for (i, _) in args.char_indices().skip(1) {
        let mut call = ToolCall {
            args: args[..i].into(),
            ..Default::default()
        };
        call.parse_input();
        let got = call
            .input
            .as_ref()
            .and_then(|v| v["code"].as_str())
            .map(String::from);
        let Some(got) = got else {
            assert!(i < 10, "no code at {i}: {:?}", &args[..i]);
            continue;
        };
        assert!(code.starts_with(&got), "{:?} -> {got:?}", &args[..i]);
        assert!(got.len() >= last, "code shrank at {:?}", &args[..i]);
        last = got.len();
    }
}
