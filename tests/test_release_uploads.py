import hashlib
import io
import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch
from urllib.error import HTTPError

from scripts import select_uploads
from scripts.check_release import PACKAGES


class SelectUploadsTests(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.source = Path(temp.name) / "source"
        self.source.mkdir()
        self.out = Path(temp.name) / "upload"
        for package in PACKAGES:
            for name in self.filenames(package):
                (self.source / name).write_bytes(name.encode())
        validation = patch.object(select_uploads, "check_artifacts")
        validation.start()
        self.addCleanup(validation.stop)

    @staticmethod
    def filenames(package):
        prefix = package.replace("-", "_") + "-0.0.1"
        return {prefix + ".tar.gz", prefix + "-py3-none-any.whl"}

    def test_missing_project_stages_only_its_artifacts(self):
        for package in ("gior", "giorlib"):
            with self.subTest(package=package):
                out = self.out.with_name(package)
                url = f"https://pypi.org/pypi/{package}/0.0.1/json"
                with patch.object(select_uploads, "urlopen", side_effect=HTTPError(url, 404, "", None, None)) as get:
                    self.assertTrue(select_uploads.select(self.source, out, "0.0.1", package))
                get.assert_called_once_with(url, timeout=20)
                self.assertEqual({file.name for file in out.iterdir()}, self.filenames(package))

    def test_retry_skips_matching_files_and_rejects_conflicting_bytes(self):
        package = "giorlib"
        filenames = sorted(self.filenames(package))
        existing = [{"filename": name, "digests": {"sha256": hashlib.sha256(name.encode()).hexdigest()}}
                    for name in filenames]
        with patch.object(select_uploads, "urlopen", return_value=io.BytesIO(json.dumps({"urls": existing[:1]}).encode())):
            self.assertTrue(select_uploads.select(self.source, self.out, "0.0.1", package))
        self.assertEqual({file.name for file in self.out.iterdir()}, {filenames[1]})
        with patch.object(select_uploads, "urlopen", return_value=io.BytesIO(json.dumps({"urls": existing}).encode())):
            self.assertFalse(select_uploads.select(self.source, self.out.with_name("matching"), "0.0.1", package))
        existing[0]["digests"]["sha256"] = "0" * 64
        with patch.object(select_uploads, "urlopen", return_value=io.BytesIO(json.dumps({"urls": existing}).encode())):
            with self.assertRaisesRegex(SystemExit, "different bytes"):
                select_uploads.select(self.source, self.out.with_name("conflicting"), "0.0.1", package)

    def test_plugin_is_not_a_pypi_project(self):
        with patch.object(select_uploads, "urlopen") as get:
            with self.assertRaisesRegex(ValueError, "Unsupported PyPI project"):
                select_uploads.select(self.source, self.out, "0.0.1", "gior-local")
        get.assert_not_called()
        self.assertFalse(self.out.exists())
