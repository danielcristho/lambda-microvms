"""Times group creation, cold join, warm join, and resume join, the way the browser does them.

  uv run --no-project --with websockets python bench/bench.py cold 5     # create groups, cold + warm joins
  (suspend the group MicroVMs)
  uv run --no-project --with websockets python bench/bench.py resume     # join the suspended groups

Writes one JSON line per run to bench/results/<phase>-<time>.jsonl.
"""

import asyncio
import json
import secrets
import statistics
import sys
import time
import urllib.request
from pathlib import Path

from websockets.asyncio.client import connect

ROOT = Path(__file__).resolve().parent
OUT = json.loads((ROOT.parent / "outputs.json").read_text())
CLIENT_ID = OUT["chat-auth-stack"]["ClientId"]
API = OUT["chat-api-stack"]["ApiUrl"]
STATE = ROOT / "results" / "state.json"  # test user token and group ids, between phases


def post(url, body, headers):
    req = urllib.request.Request(url, data=json.dumps(body).encode(), headers=headers, method="POST")
    with urllib.request.urlopen(req, timeout=30) as res:
        return json.loads(res.read())


def cognito(action, body):
    return post("https://cognito-idp.us-east-1.amazonaws.com/", {"ClientId": CLIENT_ID, **body}, {
        "Content-Type": "application/x-amz-json-1.1",
        "X-Amz-Target": f"AWSCognitoIdentityProviderService.{action}",
    })


def api(path, token, body=None):
    return post(f"{API}{path}", body or {}, {"Authorization": f"Bearer {token}", "Content-Type": "application/json"})


async def ws_join(room, id_token):
    """Seconds from WebSocket open until the MicroVM answers joined."""
    t = time.perf_counter()
    protocols = ["lambda-microvms", f"lambda-microvms.authentication.{room['token']}", "lambda-microvms.port.8080"]
    async with connect(f"wss://{room['endpoint']}/", subprotocols=protocols, open_timeout=60) as ws:
        await ws.send(json.dumps({"type": "join", "id_token": id_token}))
        while json.loads(await asyncio.wait_for(ws.recv(), 60)).get("type") != "joined":
            pass
    return time.perf_counter() - t


def timed(fn, *args):
    t = time.perf_counter()
    out = fn(*args)
    return out, time.perf_counter() - t


def join(group_id, token):
    room, api_s = timed(api, f"/groups/{group_id}/join", token)
    ws_s = asyncio.run(ws_join(room, token))
    return {"api_s": round(api_s, 3), "ws_s": round(ws_s, 3), "total_s": round(api_s + ws_s, 3)}


def save(phase, rows):
    path = ROOT / "results" / f"{phase}-{time.strftime('%Y%m%dT%H%M%S')}.jsonl"
    path.write_text("".join(json.dumps(r) + "\n" for r in rows))
    for key in [k for k in rows[0] if k.endswith("_s")]:
        vals = [r[key] for r in rows]
        print(f"  {key:16} median {statistics.median(vals):6.2f}s  min {min(vals):6.2f}s  max {max(vals):6.2f}s")
    print(f"-> {path.relative_to(ROOT.parent)}")


def cold(n):
    (ROOT / "results").mkdir(exist_ok=True)
    user, password = f"bench-{secrets.token_hex(3)}", secrets.token_urlsafe(18)
    cognito("SignUp", {"Username": user, "Password": password})
    token = cognito("InitiateAuth", {"AuthFlow": "USER_PASSWORD_AUTH",
                                     "AuthParameters": {"USERNAME": user, "PASSWORD": password}})["AuthenticationResult"]["IdToken"]
    rows = []
    for i in range(n):
        group, create_s = timed(api, "/groups", token, {"name": f"bench {i}"})
        c, w = join(group["id"], token), join(group["id"], token)
        rows.append({"group": group["id"], "create_s": round(create_s, 3),
                     **{f"cold_{k}": v for k, v in c.items()}, **{f"warm_{k}": v for k, v in w.items()}})
        print(f"{i}: create {create_s:.2f}s  cold {c['total_s']:.2f}s  warm {w['total_s']:.2f}s", flush=True)
    STATE.write_text(json.dumps({"user": user, "token": token, "groups": [r["group"] for r in rows]}))
    save("cold", rows)


def resume():
    state = json.loads(STATE.read_text())
    rows = []
    for i, g in enumerate(state["groups"]):
        r = join(g, state["token"])
        rows.append({"group": g, **{f"resume_{k}": v for k, v in r.items()}})
        print(f"{i}: resume {r['total_s']:.2f}s", flush=True)
    save("resume", rows)


if __name__ == "__main__":
    cold(int(sys.argv[2])) if sys.argv[1] == "cold" else resume()
