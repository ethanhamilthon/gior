require('client').skill{
    name='acp',
    desc='ACP reference: editor sessions, prompt blocks, updates, cancellation and plugin UI.',
    body=[=[
# Agent Client Protocol (gior acp)
An external host, often an editor, owns the interaction. Gior runs locally in its process directory. Do not assume access to open buffers, selected text, unsaved edits, the editor terminal or a TUI. Use the provided prompt and registered tools. Ask for missing context. Respond with ordinary text or Markdown, not JSON-RPC envelopes. Provide paths and line references the host can use.

## Supported exchange
One JSON-RPC 2.0 object per line on stdio. This adapter implements a subset, not every ACP feature. Start a process per workspace root. The host sends initialize; the response advertises protocolVersion 1, agentInfo, loadSession and image prompts.
1. session/new {cwd} returns {sessionId,configOptions}. Use an absolute path. The first workspace request selects the root for the process. session/list lists persisted sessions in this workspace. session/load replays saved messages, images and Lua calls; session/resume skips replay. Both return configOptions. session/set_config_option selects a model or effort from the advertised options. Use /status or /usage for session information without a model call.
2. session/prompt requires a known sessionId and an ordered prompt array. Example request:
{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"SESSION","prompt":[{"type":"text","text":"Review main.go"}]}}
Text blocks concatenate without inserted separators. Image blocks supply base64 data via {type:"image",data:...}. Embedded resources supply text or images. Resource links supply URIs, not file contents. Unlike terminal path mentions, image data is passed as input. Use the sessionId issued to the host throughout the exchange.
3. While the prompt is active the server sends session/update notifications with params.sessionId and params.update={sessionUpdate:kind,content:{type:"text",text:chunk}}. Text streams as agent_message_chunk and reasoning events as agent_thought_chunk. Each Lua invocation is one tool_call with a tool_call_update for output and text diffs from write, edit, append and remove. Shell changes are not tracked. Give an explicit answer even when a tool has displayed its own output.
4. session/cancel {sessionId} cancels the active turn and its session tasks. The prompt remains open for background tasks and automatic follow-up turns. The original prompt resolves asynchronously with stopReason end_turn or cancelled, or an error. Cancellation does not undo writes. Route interleaved updates by sessionId and replies by request id. Do not send a second concurrent prompt for the same session as steering.

## What is not available here
There is no ACP endpoint here for RPC start, steer, command.run, listPlugins, reload, TUI slash commands, editor file APIs or a permission handshake. Unknown request methods return -32601. Provider/model defaults come from client configuration and session settings; use a configured profile, startup options or a trusted package. Only g.command registrations in the acp namespace are advertised. Use a single text block with /name and no arguments. Instructions, skills, hooks and g.fn still work normally. Project packages load without a trust dialog unless --no-plugins is set. Restart the process to reload changes, then load the session again. See giorclient/acp/acp.go.
Use require('client') as in TUI. render and notify send an agent message in a session; ask and pick return nil, pin and append_input are no-ops. No custom wire methods are used.
]=],
}
