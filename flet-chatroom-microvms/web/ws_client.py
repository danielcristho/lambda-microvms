"""Browser WebSocket to a MicroVM. The token goes in a subprotocol, browsers can't send headers."""

import json
import sys


class ChatSocket:
    def __init__(self, on_open, on_message, on_close):
        self.on_open, self.on_message, self.on_close = on_open, on_message, on_close
        self.ws = None
        self._proxies = []  # keep the JS callbacks alive
        self._closed = False

    def connect(self, endpoint, token, port=8080):
        # Pasted values often carry spaces or line breaks, and one breaks the subprotocol.
        endpoint, token = "".join(endpoint.split()), "".join(token.split())
        if sys.platform != "emscripten":
            raise RuntimeError("Run the static build (just web). Only the browser WebSocket works here.")
        import js
        from pyodide.ffi import create_proxy, to_js

        if endpoint.startswith("ws://"):
            # Local server from `just local`, no MicroVM proxy and no token.
            self.ws = js.WebSocket.new(endpoint)
        else:
            host = endpoint.removeprefix("https://").removeprefix("wss://").rstrip("/")
            protocols = to_js(["lambda-microvms", f"lambda-microvms.authentication.{token}", f"lambda-microvms.port.{port}"])
            self.ws = js.WebSocket.new(f"wss://{host}/", protocols)
        self._proxies = [
            create_proxy(lambda _: self.on_open()),
            create_proxy(lambda ev: self.on_message(json.loads(ev.data))),
            create_proxy(lambda ev: None if self._closed else self.on_close(ev.code)),
        ]
        self.ws.onopen, self.ws.onmessage, self.ws.onclose = self._proxies

    def send(self, **msg):
        if self.ws is not None and not self._closed:
            self.ws.send(json.dumps(msg))

    def close(self):
        self._closed = True
        if self.ws is not None:
            try:
                self.ws.close()
            except Exception:
                pass
            self.ws = None
