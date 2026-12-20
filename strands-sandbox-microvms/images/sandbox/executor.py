"""Runs code in a worker process that can be killed on timeout.

Workers fork from a forkserver that has pandas loaded, so a new worker starts
without the import. Variables live in the worker and survive between calls
until a timeout or a reset replaces it.
"""

import contextlib
import io
import multiprocessing as mp
import traceback
from threading import Lock

ctx = mp.get_context("forkserver")
ctx.set_forkserver_preload(["numpy", "pandas"])


def worker(conn):
    namespace = {"__name__": "__sandbox__"}
    while True:
        code = conn.recv()
        buf, error = io.StringIO(), ""
        with contextlib.redirect_stdout(buf), contextlib.redirect_stderr(buf):
            try:
                exec(code, namespace)
            except BaseException:
                error = traceback.format_exc(limit=3)
        conn.send({"output": buf.getvalue()[-10000:], "error": error})


class Executor:
    def __init__(self, timeout):
        self.timeout = timeout
        self.lock = Lock()
        self.start()

    def start(self):
        self.conn, child = ctx.Pipe()
        self.proc = ctx.Process(target=worker, args=(child,), daemon=True)
        self.proc.start()

    def restart(self):
        self.proc.kill()
        self.proc.join()
        self.start()

    def run(self, code):
        with self.lock:
            self.conn.send(code)
            if self.conn.poll(self.timeout):
                try:
                    return self.conn.recv()
                except EOFError:
                    self.restart()
                    return {"output": "", "error": "The worker exited. The sandbox restarted and its variables are gone."}
            self.restart()
            return {"output": "", "error": f"Timed out after {self.timeout}s. The sandbox restarted and its variables are gone."}

    def reset(self):
        with self.lock:
            self.restart()
