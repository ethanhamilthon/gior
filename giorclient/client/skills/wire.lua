return [=[

## How package UI crosses stdio
Packages use require('gior') and require('client'), not transport-specific modules. The agent REPL cannot send protocol messages directly. Read the plugins skill for registration and examples. The peer must service these Gior extensions even during package initialization, before any session exists, and while waiting for other replies:
- client.ask {title} is a request. Return a string (empty is valid) or null to cancel.
- client.pick {title,options} is a request. Return an integer 1..#options, not a zero-based index or label, or null to cancel.
- client.pin {type,text} is a notification. Replace the transient panel with Markdown ("md") or a unified diff ("diff").
- client.notify {text}, client.render {markdown} and client.append_input {text,opts?} are notifications. Display a transient `-- text` line or Markdown, or insert into the host draft without submitting. They do not append session messages. Highlight/name options are presentation hints, not redaction.

params also includes sessionId when available. Reserve string IDs client-N for server requests; echo them exactly in JSON-RPC responses without a method, e.g. {"jsonrpc":"2.0","id":"client-1","result":1}. Interactive requests are serialized. Answer unsupported requests with an error rather than letting them hang. Do not assume the host implements these extensions. Keep stdout protocol-only, diagnostics on stderr. The shared reader (giorclient/client/wire.go) has a 16 MiB line limit and a bounded queue of 64 incoming lines; drain output continuously and avoid flooding input.
]=]
