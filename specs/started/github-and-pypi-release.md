# Prepare Gior for public release on GitHub and PyPI

Status: local preparation complete; GitHub migration, hosted dry run, and PyPI publication pending.

See [the release runbook](../../docs/release.md) for the remaining remote steps.
No refs, releases, or registry projects were modified during local preparation.

## Scope

- Publish the monorepo to a public GitHub repository. Confirm the owner, repository name, and license before the first push. Review the files and history to be published for credentials, local state, provider configuration, and private benchmark artifacts. Keep the working tree reproducible from a clean clone.
- Release all first-party distributions at `0.0.1`: `gior`, `giorlib`, `gior-local`, `gior-skills`, and `gior-herdr`. Verify that the PyPI names can be used and that the release team controls the corresponding projects before publishing. Publish the current `giortui` distribution as `gior`, without changing the `gior` executable or breaking existing Python imports. Update workspace references, internal dependency constraints, package metadata, local install scripts, and the lockfile as needed.
- Document the public installation paths and how to install or enable official plugins. Keep the editable workspace path available for contributors, and preserve the current bundled-plugin defaults without overwriting explicit user settings.

## Automated releases

- Run tests on pull requests and build wheels and source distributions for every release package from a clean checkout. Check that the tag, package metadata, and release artifacts agree on the version and that dependencies resolve without workspace-only sources.
- Use GitHub Actions and PyPI Trusted Publishing (OIDC), not long-lived API tokens. Only a protected `vX.Y.Z` tag should trigger production publishing, with `v0.0.1` as the first release. Keep publish permissions in the protected publishing job and smoke-test the exact artifacts before uploading them. Record how to retry a partially published release without re-uploading an existing file or replacing its contents.
- Verify the pipeline on TestPyPI or with a non-production dry run before publishing to PyPI. Attach release notes and link to the published packages from the GitHub release.

## Acceptance criteria

- The public repository contains the license, install instructions, and benchmark summary, but no secrets or private run artifacts. A fresh clone passes the documented test and build commands.
- `v0.0.1` produces wheels and source distributions for all five packages, and GitHub Actions publishes them automatically once the configured release protections are satisfied.
- A clean environment can install `gior==0.0.1` from PyPI, invoke `gior --help` and start `gior rpc`. `giorlib==0.0.1` imports independently, and each official plugin installs and is discovered through its published entry point.
