import importlib.util
import io
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import types
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("secret_backup", Path(__file__).with_name("secret-backup.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class SecretBackupTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        root = Path(self.temp.name)
        self.root = root
        self.home = root / "gpg"
        self.home.mkdir(mode=0o700)
        subprocess.run(["gpg", "--no-options", "--batch", "--homedir", module.gpg_path(self.home),
                        "--pinentry-mode", "loopback", "--passphrase", "fake-test-passphrase", "--quick-generate-key",
                        "Recovery Test <recovery@example.invalid>", "rsa2048", "encr", "0"],
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
        listed = subprocess.check_output(["gpg", "--no-options", "--homedir", module.gpg_path(self.home),
                                          "--with-colons", "--fingerprint", "--list-keys"], stderr=subprocess.DEVNULL).decode()
        self.fingerprint = next(line.split(":")[9] for line in listed.splitlines() if line.startswith("fpr:"))
        self.public = root / "public.asc"
        self.public.write_bytes(subprocess.check_output(["gpg", "--no-options", "--homedir", module.gpg_path(self.home),
                                                        "--armor", "--export", self.fingerprint]))
        self.secrets = root / "secrets"
        self.secrets.mkdir()
        for name in module.FILES:
            (self.secrets / name).write_text("test-only-" + name)
        self.config = root / "config.env"
        self.config.write_text("test-only-deployment-config.env")

    def test_encrypt_and_restore_only_to_new_directory(self):
        encrypted = module.encrypt(self.secrets, self.config, self.public, self.fingerprint)
        self.assertNotIn(b"test-only", encrypted)
        encrypted_path = self.root / "backup.gpg"
        encrypted_path.write_bytes(encrypted)
        with self.assertRaisesRegex(ValueError, "GPG operation failed"):
            module.decrypt(encrypted_path, self.home, "wrong-passphrase")
        archive = module.decrypt(encrypted_path, self.home, "fake-test-passphrase")
        destination = self.root / "restored"
        module.extract(archive, destination)
        for name in module.ARCHIVE_FILES:
            self.assertEqual((destination / name).read_text(), "test-only-" + name)
        with self.assertRaises(FileExistsError):
            module.extract(archive, destination)
        tampered = bytearray(encrypted)
        tampered[-8] ^= 1
        encrypted_path.write_bytes(tampered)
        with self.assertRaisesRegex(ValueError, "GPG operation failed"):
            module.decrypt(encrypted_path, self.home, "fake-test-passphrase")

    def test_wrong_fingerprint_rejected(self):
        with self.assertRaisesRegex(ValueError, "fingerprint"):
            module.encrypt(self.secrets, self.config, self.public, "A" * 40)

    def test_private_key_is_rejected_before_import(self):
        private = self.root / "private.asc"
        private.write_bytes(subprocess.check_output(["gpg", "--no-options", "--homedir", module.gpg_path(self.home),
                                                     "--batch", "--pinentry-mode", "loopback", "--passphrase", "fake-test-passphrase",
                                                     "--armor", "--export-secret-keys", self.fingerprint]))
        with self.assertRaisesRegex(ValueError, "public key"):
            module.encrypt(self.secrets, self.config, private, self.fingerprint)

    def test_unexpected_archive_member_cannot_escape(self):
        archive = io.BytesIO()
        with tarfile.open(fileobj=archive, mode="w") as tar:
            info = tarfile.TarInfo("../escape")
            info.size = 1
            tar.addfile(info, io.BytesIO(b"x"))
        destination = self.root / "restored"
        with self.assertRaisesRegex(ValueError, "unsafe"):
            module.extract(archive.getvalue(), destination)
        self.assertFalse(destination.exists())
        self.assertFalse((self.root / "escape").exists())

    def test_upload_checks_checksum_and_server_side_encryption(self):
        data = b"encrypted fixture"
        s3 = mock.MagicMock()
        def put(**kwargs):
            self.assertEqual(kwargs["Body"], data)
            s3.head_object.return_value = {"ContentLength": len(data), "ChecksumSHA256": kwargs["ChecksumSHA256"],
                                           "ServerSideEncryption": "AES256"}
        s3.put_object.side_effect = put
        with mock.patch.dict(sys.modules, {"boto3": types.SimpleNamespace(client=lambda _: s3)}):
            key = module.upload(data, "bucket")
            self.assertTrue(key.startswith("backups/secrets/"))
            hook = s3.meta.events.register.call_args.args[1]
            request = types.SimpleNamespace(headers={})
            hook(request)
            self.assertEqual(request.headers["If-None-Match"], "*")
            s3.head_object.return_value["ServerSideEncryption"] = "incorrect"
            s3.put_object.side_effect = None
            with self.assertRaisesRegex(ValueError, "verification failed"):
                module.upload(data, "bucket")


if __name__ == "__main__":
    unittest.main()
