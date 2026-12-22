"""Gradio chat on port 8080, MicroVM hooks on port 9000."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

# Imported before the snapshot, so the first chat skips the import.
from strands import Agent
from strands.models import BedrockModel
import gradio as gr
from amazon.opentelemetry.distro.exporter.otlp.aws.traces.otlp_aws_span_exporter import OTLPAwsSpanExporter
from opentelemetry import trace
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor

import tools

import os
import re
import socket
import uuid

state = {"agent": None}


def tracing(region):
    # Set up after the snapshot. An exporter made at boot signs with the build role credentials.
    headers = dict(kv.split("=", 1) for kv in os.environ["OTEL_EXPORTER_OTLP_TRACES_HEADERS"].split(","))
    exporter = OTLPAwsSpanExporter(aws_region=region, endpoint=os.environ["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"], headers=headers)
    provider = TracerProvider(resource=Resource.create())  # service.name comes from OTEL_SERVICE_NAME
    provider.add_span_processor(BatchSpanProcessor(exporter))
    trace.set_tracer_provider(provider)


def agent():
    if state["agent"] is None:
        region = os.environ.get("AWS_REGION", "us-east-1")
        tracing(region)
        state["agent"] = Agent(
            model=BedrockModel(model_id=os.environ["MODEL_ID"], region_name=region),
            tools=[tools.run_python],
            system_prompt=(
                "You answer by writing and running Python with run_python. Keep code short. "
                "When the user asks to run code, run it with run_python and show the result, even if it may fail."
            ),
            trace_attributes={"session.id": uuid.uuid4().hex},
            callback_handler=None,
        )
    return state["agent"]


async def chat(message, history):
    text = ""
    async for event in agent().stream_async(message):
        if "data" in event:
            text += event["data"]
        elif "message" in event:
            for block in event["message"]["content"]:
                if "toolUse" in block:
                    text += f"\n\n```python\n{block['toolUse']['input'].get('code', '')}\n```\n"
                elif "toolResult" in block:
                    out = "".join(c.get("text", "") for c in block["toolResult"]["content"]).strip()
                    text += f"```text\n{out or '(no output)'}\n```\n"
                    logs, tools.sandbox.events[:] = list(tools.sandbox.events), []
                    text += "".join(f"> `{line}`\n" for line in logs) + "\n"
        yield re.sub(r"<thinking>.*?(</thinking>|$)", "", text, flags=re.S)  # hide the plan that Nova writes in these tags


class Hooks(BaseHTTPRequestHandler):
    def do_POST(self):
        status = 200
        if self.path.endswith("/ready"):
            with socket.socket() as s:
                status = 200 if s.connect_ex(("127.0.0.1", 8080)) == 0 else 503
        elif self.path.endswith("/terminate"):
            tools.sandbox.close()  # the sandbox ends with the agent
        self.send_response(status)
        self.end_headers()

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    Thread(target=ThreadingHTTPServer(("0.0.0.0", 9000), Hooks).serve_forever, daemon=True).start()
    # Gradio UI config.
    olive = gr.themes.Color(
        c50="#f6f7ee", c100="#eceed9", c200="#d9ddb3", c300="#c2c886", c400="#a8b05e",
        c500="#8a9442", c600="#6b7533", c700="#545c2a", c800="#434a25", c900="#383e22", c950="#1e220f",
    )
    gr.ChatInterface(
        chat,
        title="Strands agent with a MicroVM sandbox",
        chatbot=gr.Chatbot(height=460),
        fill_height=False,
    ).launch(
        server_name="0.0.0.0", server_port=8080, ssr_mode=False,
        theme=gr.themes.Soft(primary_hue=olive, text_size=gr.themes.sizes.text_lg), css="footer {display: none !important}",
    )
