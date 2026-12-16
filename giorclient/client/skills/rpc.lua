require('client').skill{
    name='rpc',
    desc='RPC reference: JSON-RPC methods, event routing, session control and plugin UI.',
    body=[=[
# Gior JSON-RPC (gior rpc)
A host application controls sessions, UI and commands over stdio. You are the agent inside a turn; respond normally, not with wire messages unless asked for examples. Do not assume a terminal, clipboard, selected file or slash-command parser. Use registered tools for disk access. State important results explicitly; the host decides which events to display.

## Wire contract and sessions
One JSON-RPC 2.0 object per line, named object params, no batches. Omit id for notifications. Match replies by request id, not order. Request id, session ID, TurnID and command execution id are separate. Example sequence (wait for start before prompt):
{"jsonrpc":"2.0","id":1,"method":"start","params":{"provider":"local","model":"demo"}}
{"jsonrpc":"2.0","id":2,"method":"prompt","params":{"text":"Review main.go"}}

- listSessions lists this process directory's saved sessions. getSession {id} returns a snapshot including Info and Records. start {id?,cwd?,provider?,model?,effort?} selects an existing session by id or a draft and returns Info. cwd must match the canonical process directory. A draft persists on first prompt. info refreshes and returns the selection. No initialize handshake is required.
- prompt {text,images?} sends input to the selected session. turn {id?,text,images?,provider?,model?,effort?} targets an explicit session without selecting it, or creates/selects a draft if id is absent. Model options apply to the new draft. Images are base64 strings, not paths. Both methods return {"ID":"..."} on start, NOT the final answer.
- Consume method event notifications. params uses Go field names Kind, SessionID, TurnID, Text and optional Usage. Route by session and turn. Expect turn.started, input.accepted/rejected, step.started/finished, text.delta, reasoning.delta, tool.started/finished, skill.read, note (Text is an activity counter name to increment), error and turn.finished as applicable. For drop and recover events, Change.outputs and Change.images count affected objects. Keep tool output separate from assistant text. Handle stream retries/resets. turn.finished Text is completed, stopped or failed. Events can race the initiating reply; keep reading until completion.
- steer {id?,text,images?} offers new input to an active turn. Watch for acceptance/rejection. stop {id?} cancels the turn and background tasks. A background completion may steer a running turn or start another turn after turn.finished. Keep reading events while work is pending. Omitted id uses the selection. Parallelize across sessions, not within one session. close stops work in the selected session; it is not server shutdown. Stop explicit active turns and close stdin for teardown.

## Packages and commands
- listPlugins reports successfully loaded user packages, not built-in skills. reload unloads and reloads packages; use while idle and refresh command lists afterward. Project packages load automatically without TUI trust unless --no-plugins is set.
- commands lists registered Lua commands as {ns,name,desc}, including __builtin connect/model/effort. No native TUI /new or /quit. Sending slash text via prompt does not invoke a command.
- command.run {ns,name,sessionId?} dispatches g.command in the specified or selected session and returns {id} (string execution key). For example use {"ns":"__builtin","name":"effort"} after start. Handle the resulting client.pick and wait for command.finished {id,error?}, which may arrive before the start reply. command.stop {id} cancels an execution, not a turn. Refresh info after settings changes; use the next turn for new model settings.
- Errors include -32700 parse, -32600 invalid request, -32601 unknown method, -32602 invalid params and -32000 runtime failures. Check asynchronous errors too. Implementation: giorclient/rpc/rpc.go; sample peer: rpc_test.go.
]=]..require('skills.wire'),
}
