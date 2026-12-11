# In-process Giorlib client for plugins (cancelled)

The proposed `PluginClient` facade and `client_handlers` registration were not adopted. They would have added a second handler API and runtime-wide session and provider operations for plugins.

Use the [session hook contract](../inbox/plugin-active-session.md) instead: existing v2 event handlers get a reference pinned to the event's session activation; inline prompt hooks receive detached state. Plugins can import the public `giorlib` API directly without receiving the host runtime object. Do not implement a separate plugin client or loop plugins through RPC for live session access.
