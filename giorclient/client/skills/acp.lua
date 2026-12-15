require('client').skill{
    name='acp',
    desc='ACP reference: editor sessions, prompt blocks, updates, cancellation and plugin UI.',
    body=[=[
# Agent Client Protocol (gior acp)
An external host, often an editor, owns the interaction. Gior runs locally in its process directory. Do not assume access to open buffers, selected text, unsaved edits, the editor terminal or a TUI. Use the provided prompt and registered tools. Ask for missing context. Respond with ordinary text or Markdown, not JSON-RPC envelopes. Provide paths and line references the host can use.

## Supported exchange
One JSON-RPC 2.0 object per line on stdio. This adapter implements a subset, not every ACP feature. Start a process per workspace root. The host sends initialize; the response advertises protocolVersion 1, agentInfo, loadSession and image prompts.
1. session/new {cwd} returns {sessionId}. Use an absolute path resolving to the process working directory. session/load {cwd,sessionId} checks the same constraint and replays user_message_chunk and agent_message_chunk updates for stored text before returning {}. It does not reconstruct editor state or send the complete tool trace.
2. session/prompt requires a known sessionId and an ordered prompt array. Example request:
{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"SESSION","prompt":[{"type":"text","text":"Review main.go"}]}}
Text blocks concatenate without inserted separators. Image blocks supply base64 data via {type:"image",data:...}. Other block types are ignored here; do not rely on resource links being resolved. Unlike terminal path mentions, image data is passed as input. Use the sessionId issued to the host throughout the exchange.
3. While the prompt is active the server sends session/update notifications with params.sessionId and params.update={sessionUpdate:kind,content:{type:"text",text:chunk}}. Text streams as agent_message_chunk and reasoning events as agent_thought_chunk. This adapter does not forward raw tool, usage or skill events as RPC does. Give an explicit answer even when a tool has displayed its own output.
4. session/cancel {sessionId} asks the active turn to stop. The original prompt resolves asynchronously with stopReason end_turn or cancelled, or an error. Cancellation does not undo writes. Route interleaved updates by sessionId and replies by request id. Do not send a second concurrent prompt for the same session as steering.

## What is not available here
There is no ACP endpoint here for RPC start, steer, command.run, listPlugins, reload, TUI slash commands, editor file APIs or a permission handshake. Unknown request methods return -32601. Provider/model defaults come from client configuration and session settings; use a configured profile, startup options or a trusted package. g.command registers a package command, not an automatically exposed editor command. Instructions, skills, hooks and g.fn still work normally. Project packages load without a trust dialog unless --no-plugins is set. Restart the process to reload changes, then load the session again. See giorclient/acp/acp.go.
Use require('client') as in TUI. render sends an agent message in a session; ask and pick return nil, append_input is a no-op. No custom wire methods are used.
]=],
}
