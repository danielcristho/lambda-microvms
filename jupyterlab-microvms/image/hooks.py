"""Starts JupyterLab, warms a kernel with Qwen, and serves the MicroVM lifecycle hooks."""

import asyncio
import json
import subprocess
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from tornado.httpclient import AsyncHTTPClient
from tornado.websocket import websocket_connect

JUPYTER = "127.0.0.1:8080"
NOTEBOOK = "qwen.ipynb"
state = {"kernel": None, "ready": False}


def log(msg):
    print(f"[hooks] {msg}", flush=True)


async def execute(kernel_id, code):
    """Run code in a kernel over the Jupyter WebSocket and wait for the reply."""
    ws = await websocket_connect(f"ws://{JUPYTER}/api/kernels/{kernel_id}/channels")
    msg_id = uuid.uuid4().hex
    ws.write_message(json.dumps({
        "header": {"msg_id": msg_id, "msg_type": "execute_request", "session": uuid.uuid4().hex,
                   "username": "hooks", "version": "5.3", "date": ""},
        "parent_header": {}, "metadata": {}, "channel": "shell",
        "content": {"code": code, "silent": False, "store_history": False,
                    "user_expressions": {}, "allow_stdin": False, "stop_on_error": True},
    }))
    while True:
        raw = await ws.read_message()
        if raw is None:
            raise RuntimeError("kernel WebSocket closed")
        reply = json.loads(raw)
        if reply["parent_header"].get("msg_id") != msg_id:
            continue
        if reply["msg_type"] == "stream":
            log(reply["content"]["text"].strip())
        if reply["msg_type"] == "execute_reply":
            ws.close()
            if reply["content"]["status"] != "ok":
                raise RuntimeError(reply["content"])
            return


async def warm():
    client = AsyncHTTPClient()
    while True:
        try:
            await client.fetch(f"http://{JUPYTER}/api/status")
            break
        except Exception:
            await asyncio.sleep(0.5)
    resp = await client.fetch(f"http://{JUPYTER}/api/sessions", method="POST", body=json.dumps({
        "path": NOTEBOOK, "name": NOTEBOOK, "type": "notebook", "kernel": {"name": "python3"},
    }))
    kernel_id = json.loads(resp.body)["kernel"]["id"]
    t0 = time.perf_counter()
    await execute(kernel_id, "from qwen import llm, ask, load_seconds\nprint(f'model loaded in {load_seconds:.1f}s')")
    log(f"warm kernel {kernel_id} ready in {time.perf_counter() - t0:.1f}s")
    state["kernel"] = kernel_id


def warm_in_background():
    try:
        asyncio.run(warm())
        state["ready"] = True
    except Exception as e:
        log(f"warm failed: {e!r}")


class Hooks(BaseHTTPRequestHandler):
    def do_POST(self):
        hook = self.path.rsplit("/", 1)[-1]
        status = 200
        if hook == "ready":
            status = 200 if state["ready"] else 503
        elif hook == "validate":
            asyncio.run(execute(state["kernel"], "_ = ask('Say hi.', max_tokens=8)"))
        elif hook in ("run", "resume"):
            log(f"{hook} at {time.time():.3f}")
        self.send_response(status)
        self.end_headers()

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    subprocess.Popen([
        "jupyter", "lab", "--ip=0.0.0.0", "--port=8080", "--no-browser", "--allow-root",
        "--ServerApp.root_dir=/work", "--IdentityProvider.token=", "--ServerApp.password=",
        "--ServerApp.allow_origin=*", "--ServerApp.disable_check_xsrf=True",
        "--ServerApp.allow_remote_access=True",
    ])
    threading.Thread(target=warm_in_background, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 9000), Hooks).serve_forever()
