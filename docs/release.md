# Release runbook

The five first-party packages share a version. Only `gior` and `giorlib` are
published to PyPI. The three official plugins are wheels on GitHub Releases.

## Dry run

Run `uv run --locked --all-packages python -m unittest discover -v` and
`bash scripts/release-check.sh "$(mktemp -d)" --tag v0.0.1` from a clean checkout.
The script validates metadata, builds all five wheels and sdists without
workspace sources, and installs them in fresh environments. It does not publish.
Push the updated `main` and verify the **CI and release** workflow succeeds
without running the publishing jobs.

## Production setup (before tagging)

1. In PyPI, register two Pending Publishers (or existing-project publishers).
   Use owner `ethanhamilthon`, repository `gior`, and workflow `release.yml`.
   Use environment `pypi` for project `gior` and `pypi-giorlib` for `giorlib`.
   Do not register the plugins. No long-lived API token is needed.
2. On GitHub, restrict both environments to `v*` tags. Configure approval as
   appropriate, protect those tags against updates/deletions, and restrict tag
   creation to the release operator if configured with a bypass.
3. After the dry run passes, set the **repository** Actions variable
   `PUBLISH_TO_PYPI=true`. Tag the verified `main` commit `v0.0.1` and push
   the tag. Approve the environments if reviewers are configured. The two
   publishing jobs use the same checked artifact, each with its own identity.
4. Verify both PyPI versions in fresh environments. Install `gior==0.0.1`,
   run `gior --help`, and start `gior rpc`; install `giorlib==0.0.1` on its own
   and import it.

## Publish the GitHub Release

Download `release-distributions` from the **successful tagged run**, not a
branch run or a local rebuild. Attach only the three plugin wheels and include
release notes and links to both PyPI projects. Set `RUN_ID` to the tagged run ID and prepare `release-notes.md` first:

```sh
artifacts=$(mktemp -d)
gh run download "$RUN_ID" --name release-distributions --dir "$artifacts"
gh release create v0.0.1 --verify-tag --title 'Gior 0.0.1' --notes-file release-notes.md \
  "$artifacts/gior_local-0.0.1-py3-none-any.whl" \
  "$artifacts/gior_skills-0.0.1-py3-none-any.whl" \
  "$artifacts/gior_herdr-0.0.1-py3-none-any.whl"
```

In a fresh Gior environment, follow the [README plugin install example](../README.md#installation)
and confirm the three entry points are discovered.

## Partial uploads

Re-run **failed jobs**, keeping the successful build job's artifact. Each
publishing job checks PyPI's SHA-256 for any existing filenames in its project,
refuses a mismatch, and uploads only missing files. Do not rebuild to replace
existing bytes, move the tag, or delete a PyPI file to reuse its filename. If the
verified artifact has expired or bytes conflict, investigate and cut a new
version if needed.
