"""Members online in this group and message fan-out.

The first message must be join {id_token}. The server takes the name from the token.
Client to server:  join {id_token} | chat {text} | upload {name, size} | file {key, name, size}
Server to client:  joined {user} | system {text} | chat {user, text} | upload_url {name, key, url}
                   file {user, name, size, url} | error {text}
"""

import asyncio
import json

from websockets.asyncio.server import broadcast

import auth
import storage

# websocket -> username
members = {}

def send_all(**msg):
    broadcast(members, json.dumps(msg))


async def reply(ws, **msg):
    await ws.send(json.dumps(msg))


async def on_message(ws, user, msg):
    kind = msg.get("type")
    if kind == "chat":
        send_all(type="chat", user=user, text=msg.get("text", ""))
    elif kind == "upload":
        if int(msg.get("size", 0)) > storage.MAX_BYTES:
            await reply(ws, type="error", text="File is larger than 10 MB")
            return
        key = storage.new_key(msg.get("name", "file"))
        await reply(ws, type="upload_url", name=msg.get("name"), key=key, url=storage.upload_url(key))
    elif kind == "file":
        key = msg.get("key", "")
        if key.startswith("uploads/"):
            send_all(type="file", user=user, name=msg.get("name"), size=msg.get("size"), url=storage.download_url(key))


async def join(ws):
    """Waits for the join message and returns the username, or None."""
    try:
        msg = json.loads(await asyncio.wait_for(ws.recv(), timeout=10))
    except (asyncio.TimeoutError, ValueError):
        return None
    if msg.get("type") != "join":
        return None
    return await asyncio.to_thread(auth.username, msg.get("id_token", ""))


async def handle(ws):
    user = await join(ws)
    if not user:
        await ws.close(4401, "sign in required")
        return
    members[ws] = user
    await reply(ws, type="joined", user=user)
    send_all(type="system", text=f"{user} joined")
    print(f"{user} joined, {len(members)} online", flush=True)
    try:
        async for raw in ws:
            await on_message(ws, user, json.loads(raw))
    finally:
        members.pop(ws, None)
        send_all(type="system", text=f"{user} left")
        print(f"{user} left, {len(members)} online", flush=True)
