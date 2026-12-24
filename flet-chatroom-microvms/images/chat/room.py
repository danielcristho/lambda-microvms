"""Members online in this group and message fan-out.

The first message must be join {id_token}. The server takes the name from the token.
Client to server:  join {id_token} | chat {text} | upload {name, size} | file {key, name, size}
                   game {action: play | move | reset, cell}
Server to client:  joined {user} | system {text} | chat {user, text, at} | upload_url {name, key, url}
                   file {user, name, size, url, at} | game {board, players, turn, winner} | error {text}
"""

import asyncio
import json
import time
from collections import deque

from websockets.asyncio.server import broadcast

import auth
import game
import storage

# websocket -> username
members = {}
history = deque(maxlen=50)

def send_all(**msg):
    broadcast(members, json.dumps(msg))


def public(msg):
    """A file entry keeps its S3 key, and gets a fresh download link each time it is sent."""
    if msg["type"] != "file":
        return msg
    out = {k: v for k, v in msg.items() if k != "key"}
    return {**out, "url": storage.download_url(msg["key"])}


def post(**msg):
    msg["at"] = time.time()
    history.append(msg)
    send_all(**public(msg))


async def reply(ws, **msg):
    await ws.send(json.dumps(msg))


async def on_message(ws, user, msg):
    kind = msg.get("type")
    if kind == "chat":
        post(type="chat", user=user, text=msg.get("text", ""))
    elif kind == "upload":
        if int(msg.get("size", 0)) > storage.MAX_BYTES:
            await reply(ws, type="error", text="File is larger than 10 MB")
            return
        key = storage.new_key(msg.get("name", "file"))
        await reply(ws, type="upload_url", name=msg.get("name"), key=key, url=storage.upload_url(key))
    elif kind == "file":
        key = msg.get("key", "")
        if key.startswith("uploads/"):
            post(type="file", user=user, name=msg.get("name"), size=msg.get("size"), key=key)
    elif kind == "game":
        err = game.act(user, msg.get("action"), msg.get("cell"))
        if err:
            await reply(ws, type="error", text=err)
        else:
            send_all(**game.state())
    # elif kind == "join":
    #     await reply(ws, type="error", text="Already joined")
    # else:
    #     await reply(ws, type="error", text=f"Unknown message type: {kind}")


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
    await reply(ws, **game.state())  # a late joiner, or a resume, sees the board as it is
    for msg in list(history):
        await reply(ws, **public(msg))
    send_all(type="system", text=f"{user} joined")
    print(f"{user} joined, {len(members)} online", flush=True)
    try:
        async for raw in ws:
            await on_message(ws, user, json.loads(raw))
    finally:
        members.pop(ws, None)
        send_all(type="system", text=f"{user} left")
        print(f"{user} left, {len(members)} online", flush=True)
