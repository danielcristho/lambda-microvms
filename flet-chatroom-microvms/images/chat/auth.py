"""Checks the Cognito ID token, so the chat name comes from the login and not from the client."""

import os

import jwt

REGION = os.environ.get("BUCKET_REGION", "us-east-1")
POOL = os.environ.get("USER_POOL_ID", "")
CLIENT = os.environ.get("CLIENT_ID", "")
ISSUER = f"https://cognito-idp.{REGION}.amazonaws.com/{POOL}"

_keys = None


def keys():
    # Fetched on first join, after the snapshot. PyJWKClient caches the keys.
    global _keys
    if _keys is None:
        _keys = jwt.PyJWKClient(f"{ISSUER}/.well-known/jwks.json")
    return _keys


def username(id_token):
    """Returns the username, or None when the token is not valid."""
    if not POOL:
        return "local"  # ponytail: no pool when run with just local
    try:
        key = keys().get_signing_key_from_jwt(id_token).key
        claims = jwt.decode(id_token, key, algorithms=["RS256"], audience=CLIENT, issuer=ISSUER)
        return claims["cognito:username"] if claims.get("token_use") == "id" else None
    except Exception as err:
        print(f"bad token: {err}", flush=True)
        return None
