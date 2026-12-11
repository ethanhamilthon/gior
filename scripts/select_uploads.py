"""Stage only missing artifacts; matching PyPI files make a retry safe."""
import hashlib
import json
import os
import shutil
import sys
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import urlopen

from check_release import PACKAGES, check_artifacts


def select(source, destination, version):
    check_artifacts(source, version)
    destination.mkdir()
    for package in PACKAGES:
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
    source, destination, tag = sys.argv[1:]
    upload = select(Path(source), Path(destination), tag.removeprefix("v"))
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print(f"upload={str(upload).lower()}", file=output)
