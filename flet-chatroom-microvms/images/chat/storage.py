"""Presigned S3 URLs for attachments."""

import os
import re
import uuid

import boto3
from botocore.config import Config

BUCKET = os.environ.get("BUCKET", "")
REGION = os.environ.get("BUCKET_REGION", "us-east-1")
MAX_BYTES = 10 * 1024 * 1024
URL_SECONDS = 3600

_client = None


def client():
    global _client
    if _client is None:
        _client = boto3.client("s3", region_name=REGION, config=Config(signature_version="s3v4"))
    return _client


def new_key(name):
    safe = re.sub(r"[^A-Za-z0-9._-]", "_", name)[-100:] or "file"
    return f"uploads/{uuid.uuid4()}/{safe}"


def upload_url(key):
    return client().generate_presigned_url("put_object", Params={"Bucket": BUCKET, "Key": key}, ExpiresIn=300)


def download_url(key):
    return client().generate_presigned_url("get_object", Params={"Bucket": BUCKET, "Key": key}, ExpiresIn=URL_SECONDS)
