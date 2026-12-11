"""Validate release metadata and smoke-test installed artifacts, not workspace code."""
import argparse
import email
import importlib.metadata as metadata
import json
import os
import re
import subprocess
import sys
import tarfile
import tempfile
import tomllib
import zipfile
from pathlib import Path

PACKAGES = ("gior", "giorlib", "gior-local", "gior-skills", "gior-herdr")


def check_artifacts(directory, version):
    expected = {(name, kind) for name in PACKAGES for kind in ("wheel", "sdist")}
    for path in sorted(directory.iterdir()):
        if path.suffix == ".whl":
            kind = "wheel"
            with zipfile.ZipFile(path) as archive:
                member, = [name for name in archive.namelist() if name.endswith(".dist-info/METADATA")]
                data = archive.read(member)
        elif path.name.endswith(".tar.gz"):
            kind = "sdist"
            with tarfile.open(path) as archive:
                member, = [name for name in archive.getnames() if name.count("/") == 1
                           and name.endswith("/PKG-INFO")]
                with archive.extractfile(member) as file:
                    data = file.read()
        else:
            raise SystemExit(f"Unexpected artifact: {path}")
        info = email.message_from_bytes(data)
        name = info["Name"]
        stem = name.replace("-", "_") + "-" + version
        filename = stem + ("-py3-none-any.whl" if kind == "wheel" else ".tar.gz")
        if info["Version"] != version or path.name != filename or (name, kind) not in expected:
            raise SystemExit(f"Unexpected package metadata or filename: {path}")
        if any(" @ " in dep for dep in info.get_all("Requires-Dist", [])):
            raise SystemExit(f"Direct dependency reference in {path}")
        expected.remove((name, kind))
    if expected:
        raise SystemExit(f"Missing artifacts: {sorted(expected)}")


def smoke(version, lib_only):
    import giorlib
    assert giorlib.Giorlib
    assert metadata.version("giorlib") == version
    if lib_only:
        return
    from types import ModuleType

    import giortui
    from giorlib.plugins import GROUP
    assert giortui.__file__
    for name in PACKAGES:
        assert metadata.version(name) == version, name
    points = metadata.entry_points(group=GROUP)
    assert {point.name for point in points} >= {"local", "skills", "herdr"}
    for point in points:
        if point.name in {"local", "skills", "herdr"}:
            assert not point.attr and isinstance(point.load(), ModuleType), point.name
    cli = str(Path(sys.executable).with_name("gior"))
    subprocess.run([cli, "--help"], check=True, timeout=10)
    with tempfile.TemporaryDirectory() as directory:
        env = {**os.environ, "GIOR_HOME": directory}
        result = subprocess.run([cli, "rpc", "--no-plugins"], env=env, check=True, timeout=10,
                                input='{"jsonrpc":"2.0","id":1,"method":"rpc.shutdown"}\n',
                                text=True, capture_output=True)
        replies = map(json.loads, result.stdout.splitlines())
        assert any(reply.get("id") == 1 and "result" in reply for reply in replies), result.stdout


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag")
    parser.add_argument("--artifacts", type=Path)
    parser.add_argument("--smoke", choices=("lib", "all"))
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    version = tomllib.loads((root / "giortui/pyproject.toml").read_text())["project"]["version"]
    if args.tag and (not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", args.tag) or args.tag != f"v{version}"):
        raise SystemExit(f"Tag {args.tag!r} does not match v{version}")
    if args.artifacts:
        check_artifacts(args.artifacts, version)
    if args.smoke:
        smoke(version, args.smoke == "lib")


if __name__ == "__main__":
    main()
