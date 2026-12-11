# Release runbook

The five first-party distributions share a version. `gior` is the distribution
name; the CLI remains `gior` and the Python package remains `giortui`.

## Dry run

Run `uv run --locked --all-packages python -m unittest discover -v` and
`bash scripts/release-check.sh "$(mktemp -d)" --tag v0.0.1` from a clean checkout.
The script checks version alignment, builds five wheels and five sdists without
workspace sources, and installs them into fresh environments. It does not
publish. After pushing the new main, run **CI and release** manually on `main`
first to validate the same workflow without the publish job.

## Production setup (before tagging)

1. Confirm PyPI ownership or register a pending publisher for each of `gior`,
   `giorlib`, `gior-local`, `gior-skills`, `gior-herdr`. A missing public project
   does not guarantee the name is available. Configure Trusted Publishing for
   owner `ethanhamilthon`, repo `gior`, workflow `release.yml`, environment `pypi`.
2. Create a `pypi` GitHub environment with required review and deployment limited
   to release tags. Protect `v*` tags with a ruleset that restricts creation and
   prevents updates/deletes. Keep the publish variable off during migration.
3. After verifying the dry run and confirming the GitHub migration, set repository
   variable `PUBLISH_TO_PYPI=true`. Push `v0.0.1` pointing at the verified `main`
   commit. The workflow checks the tag against the package metadata and permits
   publishing only for a protected tag push. Approve the environment after
   inspecting the build job. No long-lived PyPI API token is needed.
4. Install `gior==0.0.1` from PyPI in a new environment, run `gior --help`,
   start `gior rpc`, and verify `giorlib` and the official plugin entry points.
   Create the GitHub Release only after verifying the uploads; include release
   notes and links to all five PyPI versions.

## Partial uploads

Re-run **failed jobs**, not the whole workflow: keep the successful build job's
`release-distributions` artifact. The publish job compares PyPI's SHA-256 for
existing filenames against that exact artifact, refuses a mismatch, and only
uploads missing files. Do not rebuild to replace existing bytes, move the tag,
or delete a PyPI file to try to reuse its filename. If the verified artifact has
expired or bytes conflict, investigate and cut a new version if needed.
