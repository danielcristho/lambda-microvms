"""Gradio chat for one session on :8080, and the MicroVM hooks on :9000."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

# Imported before the snapshot, so the first chat skips the import.
from strands import Agent
from strands.models import BedrockModel
import gradio as gr

import tools

import os
import socket
import uuid

state = {"agent": None}


def agent():
    # Created on the first chat, after the snapshot, so each MicroVM gets its own session ID.
    if state["agent"] is None:
        state["agent"] = Agent(
            model=BedrockModel(model_id=os.environ["MODEL_ID"], region_name=os.environ["AWS_REGION"]),
            tools=[tools.run_python],
            system_prompt="You answer by writing and running Python with run_python. Keep code short.",
            trace_attributes={"session.id": uuid.uuid4().hex},
            callback_handler=None,
        )
    return state["agent"]


async def chat(message, history):
    # ponytail: Gradio history is ignored, the Strands agent keeps the conversation itself
    text = ""
    async for event in agent().stream_async(message):
        if "data" in event:
            text += event["data"]
        elif "message" in event:
            # Show the code the agent ran and what the sandbox printed.
            for block in event["message"]["content"]:
                if "toolUse" in block:
                    text += f"\n\n```python\n{block['toolUse']['input'].get('code', '')}\n```\n"
                elif "toolResult" in block:
                    out = "".join(c.get("text", "") for c in block["toolResult"]["content"]).strip()
                    text += f"```text\n{out or '(no output)'}\n```\n\n"
        yield text


class Hooks(BaseHTTPRequestHandler):
    def do_POST(self):
        status = 200
        if self.path.endswith("/ready"):
            # Snapshot only once Gradio listens on 8080.
            with socket.socket() as s:
                status = 200 if s.connect_ex(("127.0.0.1", 8080)) == 0 else 503
        elif self.path.endswith("/terminate"):
            tools.sandbox.close()  # the sandbox ends with its agent
        self.send_response(status)
        self.end_headers()

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    Thread(target=ThreadingHTTPServer(("0.0.0.0", 9000), Hooks).serve_forever, daemon=True).start()
    gr.ChatInterface(
        chat,
        title="Strands agent with a MicroVM sandbox",
        description="The agent writes Python and runs it in a separate MicroVM with no internet access.",
    ).launch(server_name="0.0.0.0", server_port=8080, ssr_mode=False)
