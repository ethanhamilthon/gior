"""Stage only missing artifacts; matching PyPI files make a retry safe."""
import argparse
import hashlib
import json
import os
import shutil
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import urlopen

if __package__:
    from .check_release import check_artifacts
else:
    from check_release import check_artifacts

PYPI_PROJECTS = ("gior", "giorlib")


def select(source, destination, version, package):
    if package not in PYPI_PROJECTS:
        raise ValueError(f"Unsupported PyPI project: {package}")
    check_artifacts(source, version)
    destination.mkdir()
    prefix = f"{package.replace('-', '_')}-{version}"
    try:
        with urlopen(f"https://pypi.org/pypi/{package}/{version}/json", timeout=20) as response:
            existing = {file["filename"]: file["digests"]["sha256"] for file in json.load(response)["urls"]}
    except HTTPError as exc:
        if exc.code != 404:
            raise
        existing = {}
    for filename in (prefix + ".tar.gz", prefix + "-py3-none-any.whl"):
        artifact = source / filename
        if filename not in existing:
            shutil.copy2(artifact, destination / filename)
        elif hashlib.sha256(artifact.read_bytes()).hexdigest() != existing[filename]:
            raise SystemExit(f"PyPI already has different bytes for {filename}; refusing to publish")
    return any(destination.iterdir())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("destination", type=Path)
    parser.add_argument("tag")
    parser.add_argument("package", choices=PYPI_PROJECTS)
    args = parser.parse_args()
    upload = select(args.source, args.destination, args.tag.removeprefix("v"), args.package)
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print(f"upload={str(upload).lower()}", file=output)
