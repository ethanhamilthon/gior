# Explicit provider setup through `/connect`

Status: implemented.

## Goal

In the TUI, `/connect` is the only way to add, edit, or select a provider. Exporting an OpenAI SDK environment variable must not create a provider, select one, or fill in its settings. Headless clients must configure providers explicitly through their existing Giorlib or RPC APIs; they do not need a TUI.

## Behavior

- Remove `$OPENAI_API_KEY` as the default in the OpenAI preset. Presets may suggest a name, endpoint, and protocol, but the key field starts blank for a new provider. Opening or cancelling `/connect` must not write a provider or change the session selection.
- Keep explicit `$VAR` references in a saved provider's key field, including existing `$OPENAI_API_KEY` references. These are user-supplied secret references, not auto-discovery. Use a generic `$ENV_VAR` example in help. If the configured variable is unset or empty, report which variable needs configuring without exposing its value. Do not fall back to an SDK credential. An intentionally blank key still works for local providers that do not require authentication.
- At the shared SDK construction boundary, use the configured endpoint or Gior's fixed OpenAI default. Audit the pinned SDK for implicit environment defaults affecting the endpoint, credentials, organization, or project; ensure those cannot override or supplement the selected provider's settings. Apply this to both turns and model listing. Do not mutate `os.environ` to suppress SDK defaults, and preserve explicitly configured provider headers.
- A fresh store still starts without a provider; prompting in an unconfigured TUI session points to `/connect`. Preserve saved providers and normal session restore/inheritance. Do not remove `provider.save` from Giorlib/RPC or change explicit headless setup or model probes into implicit registration.

## Acceptance

- With OpenAI SDK environment settings present, a fresh TUI has no default provider or prefilled key; cancelling the wizard leaves state unchanged.
- With those same settings present, client construction and model listing honor explicit provider settings and the fixed default when the endpoint is omitted. Test with a fake transport, without network access.
- Existing explicit key references still resolve; missing references fail clearly; literal keys, keyless local providers, and headless setup still work. Update `docs/runtime.md` and TUI help as needed.
