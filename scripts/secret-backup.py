#!/usr/bin/env python3
"""Encrypt a fixed set of central-service files to an offline recovery key."""
import argparse
import base64
from datetime import datetime, timezone
import getpass
import hashlib
import io
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tarfile
import tempfile
import uuid
import warnings

FILES = ("db-owner-password", "db-app-password", "db-owner-url", "db-app-url", "github-client-secret")
ARCHIVE_FILES = (*FILES, "deployment-config.env")
MAX_FILE = 16 * 1024
MAX_ARCHIVE = 256 * 1024


def fail(message):
    raise ValueError(message)


def read_regular(path):
    # Reject links and oversized files, including changes between stat and open.
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0)
    if path.is_symlink():
        fail("Secret files must not be symlinks")
    fd = os.open(path, flags)
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_size < 1 or info.st_size > MAX_FILE:
            fail("Secret files must be regular, nonempty and at most 16 KiB")
        data = stream.read(MAX_FILE + 1)
        if len(data) != info.st_size:
            fail("A secret file changed while reading")
        return data


def make_archive(secret_dir, config):
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode="w") as tar:
        for name in ARCHIVE_FILES:
            data = read_regular(config if name == "deployment-config.env" else secret_dir / name)
            info = tarfile.TarInfo(name)
            info.size, info.mode, info.mtime = len(data), 0o600, 0
            tar.addfile(info, io.BytesIO(data))
    if archive.tell() > MAX_ARCHIVE:
        fail("Archive exceeds the size limit")
    return archive.getvalue()


def run_gpg(args, data=None):
    result = subprocess.run(["gpg", "--no-options", "--batch", "--no-tty", *args],
                            input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False)
    if result.returncode:
        fail("GPG operation failed; check the key, fingerprint, or encrypted archive")
    return result.stdout


def gpg_path(path):
    if os.name == "nt":
        # Git for Windows ships an MSYS GPG, which expects /c/... paths.
        return subprocess.check_output(["cygpath", "-u", str(path)], text=True).strip()
    return str(path)


def decrypt(encrypted_path, home, passphrase):
    if not encrypted_path.is_file() or not 0 < encrypted_path.stat().st_size <= MAX_ARCHIVE * 2:
        fail("Encrypted archive is empty or too large")
    if "\n" in passphrase or "\r" in passphrase:
        fail("The passphrase must be a single line")
    # The passphrase is supplied only over stdin, never as an argument or env var.
    return run_gpg(["--homedir", gpg_path(home), "--pinentry-mode", "loopback", "--passphrase-fd", "0",
                    "--decrypt", gpg_path(encrypted_path)], (passphrase + "\n").encode("utf-8"))


def encrypt(secret_dir, config, public_key, expected_fingerprint):
    fingerprint = expected_fingerprint.upper().replace(" ", "")
    if not re.fullmatch(r"[0-9A-F]{40}", fingerprint):
        fail("A full 40-character OpenPGP fingerprint is required")
    key = read_regular(public_key)
    with tempfile.TemporaryDirectory(prefix="kc-gpg-") as home:
        os.chmod(home, 0o700)
        gpg_home = gpg_path(home)
        preview = run_gpg(["--homedir", gpg_home, "--import-options", "show-only", "--dry-run",
                           "--with-colons", "--import"], key).decode("utf-8")
        if any(line.split(":", 1)[0] in {"sec", "ssb"} for line in preview.splitlines()):
            fail("Only an exported public key may be supplied")
        run_gpg(["--homedir", gpg_home, "--import"], key)
        listing = run_gpg(["--homedir", gpg_home, "--with-colons", "--fingerprint", "--list-keys"]).decode("utf-8")
        records = [line.split(":") for line in listing.splitlines()]
        if sum(row[0] == "pub" for row in records) != 1:
            fail("Public key file must contain exactly one primary key")
        actual = next((row[9] for row in records if row[0] == "fpr"), "")
        if actual != fingerprint:
            fail("Public key fingerprint does not match the independently verified fingerprint")
        return run_gpg(["--homedir", gpg_home, "--trust-model", "always", "--recipient", fingerprint,
                        "--encrypt"], make_archive(secret_dir, config))


def extract(archive, destination):
    if len(archive) > MAX_ARCHIVE:
        fail("Decrypted archive exceeds the size limit")
    # Validate every member before creating any file; never trust archive paths.
    contents = {}
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:") as tar:
        for member in tar:
            if member.name not in ARCHIVE_FILES or member.name in contents or not member.isfile() or not 0 < member.size <= MAX_FILE:
                fail("Archive contains an unexpected or unsafe member")
            stream = tar.extractfile(member)
            if stream is None:
                fail("Archive member cannot be read")
            contents[member.name] = stream.read(MAX_FILE + 1)
            if len(contents[member.name]) != member.size:
                fail("Archive member is incomplete")
    if set(contents) != set(ARCHIVE_FILES):
        fail("Archive is missing required files")
    destination.mkdir(mode=0o700, parents=False, exist_ok=False)
    for name in ARCHIVE_FILES:
        fd = os.open(destination / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as stream:
            stream.write(contents[name])


def upload(encrypted, bucket):
    # Import only on the EC2 uploader; recovery does not need AWS credentials.
    import boto3

    if not bucket or not encrypted or len(encrypted) > MAX_ARCHIVE * 2:
        fail("Encrypted archive is empty, too large, or the bucket is missing")
    checksum = base64.b64encode(hashlib.sha256(encrypted).digest()).decode("ascii")
    key = f"backups/secrets/{datetime.now(timezone.utc):%Y%m%dT%H%M%SZ}-{uuid.uuid4().hex}.gpg"
    s3 = boto3.client("s3")

    def prevent_overwrite(request, **_kwargs):
        request.headers["If-None-Match"] = "*"

    s3.meta.events.register("before-sign.s3.PutObject", prevent_overwrite)
    s3.put_object(Bucket=bucket, Key=key, Body=encrypted, ServerSideEncryption="AES256",
                  ChecksumAlgorithm="SHA256", ChecksumSHA256=checksum)
    remote = s3.head_object(Bucket=bucket, Key=key, ChecksumMode="ENABLED")
    if (remote.get("ContentLength") != len(encrypted) or remote.get("ChecksumSHA256") != checksum
            or remote.get("ServerSideEncryption") != "AES256"):
        fail("S3 verification failed; retain the object for investigation")
    return key


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    backup = sub.add_parser("encrypt")
    backup.add_argument("secret_dir", type=Path)
    backup.add_argument("config", type=Path)
    backup.add_argument("public_key", type=Path)
    backup.add_argument("fingerprint")
    backup.add_argument("output", type=Path)
    backup.add_argument("--bucket", help="Upload the newly encrypted archive to this S3 bucket")
    restore = sub.add_parser("extract")
    restore.add_argument("encrypted", type=Path)
    restore.add_argument("destination", type=Path)
    restore.add_argument("--gpg-home", type=Path, required=True)
    args = parser.parse_args()
    os.umask(0o077)
    if args.command == "encrypt":
        encrypted = encrypt(args.secret_dir, args.config, args.public_key, args.fingerprint)
        fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as out:
            out.write(encrypted)
        print("Encrypted secret backup created")
        if args.bucket:
            key = upload(encrypted, args.bucket)
            print(f"Encrypted secret backup verified: s3://{args.bucket}/{key}")
    elif args.command == "extract":
        # Fail closed if this terminal cannot hide the recovery passphrase.
        with warnings.catch_warnings():
            warnings.simplefilter("error", getpass.GetPassWarning)
            passphrase = getpass.getpass("Recovery key passphrase: ")
        extract(decrypt(args.encrypted, args.gpg_home, passphrase), args.destination)
        print("Secret files restored to a new directory")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, tarfile.TarError, getpass.GetPassWarning, subprocess.SubprocessError) as exc:
        print(f"Secret backup failed: {exc}", file=sys.stderr)
        sys.exit(1)
