use super::params::params;
use crate::types::*;
use serde_json::json;

#[test]
fn params_merge_roles_and_drop_foreign_thinking() {
    let thinking = |protocol, encrypted: &str| {
        Message::Thinking(Thinking {
            id: "r1".into(),
            text: "t".into(),
            encrypted: Some(encrypted.into()),
            protocol,
        })
    };
    let call = |id: &str, args: &str| {
        Message::ToolCall(ToolCall {
            id: id.into(),
            name: "lua".into(),
            args: args.into(),
            input: None,
        })
    };
    let output = |id: &str, images: Vec<String>| {
        Message::ToolOutput(ToolOutput {
            call_id: id.into(),
            output: "ok".into(),
            is_error: false,
            images,
        })
    };
    let s = Session {
        model: "claude-x".into(),
        messages: vec![
            Message::System("sys".into()),
            Message::User("hi".into()),
            thinking(Protocol::Openai, "enc"),
            thinking(Protocol::Anthropic, "sig"),
            Message::Agent("let me look".into()),
            call("a", "{\"code\":\"1\"}"),
            call("b", ""),
            output("a", vec!["data:image/png;base64,AAAA".into()]),
            output("b", vec![]),
            Message::User("queued".into()),
        ],
        ..Default::default()
    };
    let tool = Tool {
        name: "lua".into(),
        description: "run".into(),
        parameters: json!({"type": "object"}),
    };
    let p = params(&s, &[tool]);
    assert_eq!(p["system"][0]["text"], "sys");
    assert_eq!(p["system"][0]["cache_control"]["type"], "ephemeral");
    assert_eq!(p["tools"][0]["input_schema"]["type"], "object");
    assert!(p.get("thinking").is_none());
    let m = p["messages"].as_array().unwrap();
    let roles: Vec<_> = m.iter().map(|m| m["role"].as_str().unwrap()).collect();
    assert_eq!(roles, ["user", "assistant", "user"]);
    let types = |i: usize| -> Vec<String> {
        m[i]["content"]
            .as_array()
            .unwrap()
            .iter()
            .map(|b| b["type"].as_str().unwrap().into())
            .collect()
    };
    assert_eq!(types(1), ["thinking", "text", "tool_use", "tool_use"]);
    assert_eq!(m[1]["content"][0]["signature"], "sig");
    assert_eq!(m[1]["content"][2]["input"]["code"], "1");
    assert_eq!(m[1]["content"][3]["input"], json!({}));
    assert_eq!(types(2), ["tool_result", "tool_result", "text"]);
    let image = &m[2]["content"][0]["content"][1]["source"];
    assert_eq!(
        (image["media_type"].as_str(), image["data"].as_str()),
        (Some("image/png"), Some("AAAA"))
    );
    assert_eq!(m[2]["content"][2]["cache_control"]["type"], "ephemeral");
}
