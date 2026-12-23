"""Calls the chat API for rooms, invites, and MicroVM endpoints/tokens."""

import json

from pyodide.http import pyfetch

import config
from services.cognito import AuthError


async def _req(path, id_token, method="POST", body=None):
    headers = {"Authorization": f"Bearer {id_token}"}
    kwargs = {"method": method, "headers": headers}
    if body is not None:
        headers["Content-Type"] = "application/json"
        kwargs["body"] = json.dumps(body)
    res = await pyfetch(f"{config.API_URL}{path}", **kwargs)
    data = await res.json()
    if not res.ok:
        raise AuthError(data.get("error", data.get("message", f"API error {res.status}")))
    return data


async def list_groups(id_token):
    data = await _req("/groups", id_token, method="GET")
    return data.get("groups", [])


async def create_group(id_token, name):
    return await _req("/groups", id_token, method="POST", body={"name": name})


async def invite_user(id_token, group_id, username):
    return await _req(f"/groups/{group_id}/invite", id_token, method="POST", body={"username": username})


async def join_group(id_token, group_id):
    """Returns {room, name, endpoint, token}. First call can take a few seconds while the MicroVM starts."""
    return await _req(f"/groups/{group_id}/join", id_token, method="POST")


async def join_lobby(id_token):
    return await join_group(id_token, "lobby")
