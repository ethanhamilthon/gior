# AGENTS.md

Project rules:
- Everything in project is english, UI, Docs, Specs, eveything. But talk to user in his language
- Read-only by default, specs first, change code only after user gives a permission

Modules:
- giorlib - corelib: agentloop, store, providers, plugin api and tool running
- giortui - tui and thin rpc client, uses giorlib as a dependecy
- plugins - official gior plugins from authors

When there is new idea/fix/feature, think to implement it as a plugin first. If it is not possible then in clients (tui/rpc). Only at the end suggest how to implement it in core, since we should keep core as small as possible

Specs:
- all specs are in `specs` folder
- put new specs into `inbox`, when you start working on it into `started`, when you finished and verified everything into `done`
- if the spec in cancelled or user decided to not do it, put it into `cancelled` folder, so other agents can know which decisions we did not take
- if the spec is really old and has no value for next agents, put it in `archive`
