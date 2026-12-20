"""Serves POST :8080/exec for the agent and the image hooks on :9000."""

import json
import os
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

from executor import Executor

TIMEOUT_SECONDS = int(os.environ.get("SANDBOX_TIMEOUT", "30"))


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
            t0 = time.perf_counter()
            result = executor.run(body["code"])
            self.reply(200, result | {"seconds": round(time.perf_counter() - t0, 3)})
        elif path.endswith("/ready"):
            self.reply(200)
        elif path.endswith("/validate"):
            # Touch pandas so Lambda prefetches its pages on run, then start clean.
            result = executor.run("import pandas as pd\nprint(pd.DataFrame({'a': [1, 2]}).describe())")
            executor.reset()
            self.reply(500 if result["error"] else 200)
        else:
            self.reply(404)

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    executor = Executor(TIMEOUT_SECONDS)
    Thread(target=ThreadingHTTPServer(("0.0.0.0", 9000), Handler).serve_forever, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
