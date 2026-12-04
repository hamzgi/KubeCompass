#!/usr/bin/env python3
"""Back up the central PostgreSQL database using the EC2 instance role."""
import base64
import hashlib
import os
import subprocess
import sys
import tempfile
import uuid
from datetime import datetime, timezone

import boto3

MAX_SIZE = 5 * 1024 * 1024 * 1024


def digest(path):
    checksum = hashlib.sha256()
    with open(path, "rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(chunk)
    return base64.b64encode(checksum.digest()).decode("ascii")


def backup(container, bucket, scratch):
    if not container or not bucket or not os.path.isdir(scratch):
        raise ValueError("Container, bucket and an existing scratch directory are required")
    os.umask(0o077)
    fd, path = tempfile.mkstemp(prefix="kubecompass-", suffix=".dump", dir=scratch)
    try:
        with os.fdopen(fd, "wb") as archive:
            subprocess.run(["docker", "exec", container, "pg_dump", "-U", "kubecompass_owner",
                            "-d", "kubecompass", "--format=custom", "--no-owner", "--no-privileges"],
                           stdout=archive, check=True)
        with open(path, "rb") as archive:
            subprocess.run(["docker", "exec", "-i", container, "pg_restore", "--list"],
                           stdin=archive, stdout=subprocess.DEVNULL, check=True)
        size = os.path.getsize(path)
        if not 0 < size <= MAX_SIZE:
            raise ValueError("Backup is empty or exceeds the 5 GiB single-upload limit")
        checksum = digest(path)
        key = f"backups/{datetime.now(timezone.utc):%Y%m%dT%H%M%SZ}-{uuid.uuid4().hex}.dump"
        s3 = boto3.client("s3")

        # Older botocore versions do not expose IfNoneMatch for PutObject.
        # Add the conditional before signing so an existing object is never overwritten.
        def prevent_overwrite(request, **_kwargs):
            request.headers["If-None-Match"] = "*"

        s3.meta.events.register("before-sign.s3.PutObject", prevent_overwrite)
        with open(path, "rb") as archive:
            s3.put_object(Bucket=bucket, Key=key, Body=archive, ServerSideEncryption="AES256",
                          ChecksumAlgorithm="SHA256", ChecksumSHA256=checksum)
        remote = s3.head_object(Bucket=bucket, Key=key, ChecksumMode="ENABLED")
        if (remote.get("ContentLength") != size or remote.get("ChecksumSHA256") != checksum
                or remote.get("ServerSideEncryption") != "AES256"):
            raise RuntimeError("Uploaded backup verification failed; retain the object for investigation")
        print(f"Encrypted S3 backup verified: s3://{bucket}/{key}")
    finally:
        os.unlink(path)


if __name__ == "__main__":
    if len(sys.argv) != 4:
        sys.exit(f"Usage: {sys.argv[0]} POSTGRES_CONTAINER S3_BUCKET ENCRYPTED_SCRATCH_DIRECTORY")
    try:
        backup(*sys.argv[1:])
    except Exception as exc:
        print(f"Backup failed: {exc}", file=sys.stderr)
        sys.exit(1)
