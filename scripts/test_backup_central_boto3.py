import importlib.util
import os
from pathlib import Path
import sys
import tempfile
import types
import unittest
from unittest import mock

sys.modules.setdefault("boto3", types.ModuleType("boto3"))
spec = importlib.util.spec_from_file_location("backup", Path(__file__).with_name("backup-central-boto3.py"))
backup_module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup_module)


class BackupTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.s3 = mock.MagicMock()
        self.client = mock.patch.object(backup_module.boto3, "client", create=True, return_value=self.s3)
        self.client.start()
        self.addCleanup(self.client.stop)
        self.process = mock.patch.object(backup_module.subprocess, "run", side_effect=self.fake_process)
        self.process.start()
        self.addCleanup(self.process.stop)
        self.s3.put_object.side_effect = self.fake_put

    def fake_process(self, args, **kwargs):
        if "pg_dump" in args:
            kwargs["stdout"].write(b"valid backup fixture")
        elif "pg_restore" in args:
            self.assertEqual(kwargs["stdin"].read(), b"valid backup fixture")

    def fake_put(self, **kwargs):
        self.assertEqual(kwargs["Body"].read(), b"valid backup fixture")
        self.assertEqual(kwargs["ServerSideEncryption"], "AES256")
        self.s3.head_object.return_value = {
            "ContentLength": len(b"valid backup fixture"),
            "ChecksumSHA256": kwargs["ChecksumSHA256"],
            "ServerSideEncryption": "AES256",
        }

    def assert_cleaned(self):
        self.assertEqual(os.listdir(self.directory.name), [])

    def test_success_checks_remote_and_never_overwrites(self):
        backup_module.backup("db", "bucket", self.directory.name)
        hook = self.s3.meta.events.register.call_args.args[1]
        request = types.SimpleNamespace(headers={})
        hook(request)
        self.assertEqual(request.headers["If-None-Match"], "*")
        self.s3.head_object.assert_called_once()
        self.assert_cleaned()

    def test_upload_failure_cleans_local_archive(self):
        self.s3.put_object.side_effect = RuntimeError("upload failed")
        with self.assertRaisesRegex(RuntimeError, "upload failed"):
            backup_module.backup("db", "bucket", self.directory.name)
        self.s3.head_object.assert_not_called()
        self.assert_cleaned()

    def test_checksum_mismatch_is_failure(self):
        def mismatched(**kwargs):
            self.fake_put(**kwargs)
            self.s3.head_object.return_value["ChecksumSHA256"] = "incorrect"
        self.s3.put_object.side_effect = mismatched
        with self.assertRaisesRegex(RuntimeError, "verification failed"):
            backup_module.backup("db", "bucket", self.directory.name)
        self.assert_cleaned()


if __name__ == "__main__":
    unittest.main()
