# Release Gior on GitHub and PyPI

Status: complete. [Gior 0.0.1](https://github.com/ethanhamilthon/gior/releases/tag/v0.0.1) is published. The [tagged workflow](https://github.com/ethanhamilthon/gior/actions/runs/48791982725) passed, PyPI checksums matched the tagged build, and fresh environments verified the CLI, RPC, standalone library, and all three GitHub-hosted plugins.

## Distribution plan

- All five first-party packages share version `0.0.1` and are built and smoke-tested together. Publish only `gior` and `giorlib` to PyPI. The distribution and executable are named `gior`; the Python package remains `giortui`.
- Distribute `gior-local`, `gior-skills`, and `gior-herdr` as wheels attached to the GitHub Release. Document installation via versioned GitHub asset URLs. Do not register or upload plugin projects on PyPI.
- Use PyPI Trusted Publishing with two separate identities: `gior` in GitHub environment `pypi`, and `giorlib` in `pypi-giorlib`. Both use `ethanhamilthon/gior` and `release.yml`. PyPI permits only one pending project per publisher identity.

## Workflow

- Run workspace tests on Linux and macOS. Build all five wheels and sdists from a clean checkout, verify the tag against package metadata, and smoke-test installation without workspace-only sources.
- Use the same tested build artifact in both publish jobs. Only a protected release tag push to `ethanhamilthon/gior` with `PUBLISH_TO_PYPI=true` can publish. Give OIDC permissions only to the publishing jobs. Each job selects only its project's wheel and sdist and skips already-uploaded files with matching SHA-256; a mismatch must fail. One project's failure must not cancel the other's job.
- After a non-publishing hosted run of the updated workflow, push the release tag on the verified commit. Once both PyPI projects are verified, create the GitHub Release with the three plugin wheels from the same tagged build and link to the two PyPI projects in the release notes. See the [release runbook](../../docs/release.md).

## Acceptance criteria

- A clean checkout passes the documented tests and builds all ten artifacts with consistent metadata.
- A protected `v0.0.1` push publishes `gior` and `giorlib` to PyPI through their respective environments. No plugin artifacts are staged for PyPI. Retrying failed jobs does not re-upload files with matching bytes.
- In a fresh environment, `gior==0.0.1` installs from PyPI, `gior --help` and `gior rpc` work, and `giorlib==0.0.1` imports independently. The three plugin wheels install from GitHub Release URLs and their `gior.plugins` entry points are discovered.
