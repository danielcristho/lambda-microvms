"""Runs Python code sent by the agent and serves the MicroVM image hooks.

POST :8080/exec {"code": "..."} -> {"output": "...", "error": "..."}
Variables live in one namespace, so they survive between calls and across suspend.
"""

import contextlib
import io
import json
import traceback
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Lock, Thread

import numpy  # noqa: F401
import pandas  # noqa: F401

namespace = {"__name__": "__sandbox__"}
lock = Lock()


def run(code):
    buf = io.StringIO()
    error = ""
    with lock, contextlib.redirect_stdout(buf), contextlib.redirect_stderr(buf):
        try:
            exec(code, namespace)
        except Exception:
            error = traceback.format_exc(limit=3)
    return {"output": buf.getvalue()[-10000:], "error": error}


class Handler(BaseHTTPRequestHandler):
    def reply(self, status, body=None):
        data = json.dumps(body).encode() if body is not None else b""
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_POST(self):
        path = self.path.rstrip("/")
        if path == "/exec":
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            self.reply(200, run(body["code"]))
        elif path.endswith("/ready"):
            self.reply(200)
        elif path.endswith("/validate"):
            result = run("import pandas as pd\nprint(pd.DataFrame({'a': [1, 2]}).describe())")
            self.reply(500 if result["error"] else 200)
            namespace.clear()
            namespace["__name__"] = "__sandbox__"
        else:
            self.reply(404)

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    Thread(target=ThreadingHTTPServer(("0.0.0.0", 9000), Handler).serve_forever, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
