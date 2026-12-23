"""Image hooks on port 9000."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread


class Hooks(BaseHTTPRequestHandler):
    def do_POST(self):
        ok = self.path.rstrip("/").endswith(("/ready", "/validate"))
        self.send_response(200 if ok else 404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, format, *args):
        pass


def start(port=9000):
    Thread(target=ThreadingHTTPServer(("0.0.0.0", port), Hooks).serve_forever, daemon=True).start()
