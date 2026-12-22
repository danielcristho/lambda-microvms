"""Client for one sandbox MicroVM. Start, run code, terminate."""

from opentelemetry import trace

import boto3
import requests
import os
import time

tracer = trace.get_tracer("strands-sandbox")


class Sandbox:
    def __init__(self, region):
        self.region = region
        self.client = self.id = self.url = self.token = None
        self.expires = 0.0
        self.events = [] # log lines for debugging

    # Log line, debug mode.
    def log(self, line):
        print(f"[sandbox] {line}")
        self.events.append(line)

    def start(self):
        self.client = boto3.client("lambda-microvms", region_name=self.region) # keep the build role credntial.
        with tracer.start_as_current_span("sandbox.start") as span:
            vm = self.client.run_microvm(
                imageIdentifier=os.environ["SANDBOX_IMAGE_ARN"],
                executionRoleArn=os.environ["SANDBOX_ROLE_ARN"],
                egressNetworkConnectors=[os.environ["SANDBOX_CONNECTOR"]],
                idlePolicy={"maxIdleDurationSeconds": 60, "suspendedDurationSeconds": 3600, "autoResumeEnabled": True},
                maximumDurationInSeconds=3600,
                logging={"cloudWatch": {"logGroup": os.environ["SANDBOX_LOG_GROUP"]}},
            )
            self.id, self.url = vm["microvmId"], "https://" + vm["endpoint"].removeprefix("https://")
            span.set_attribute("microvm.id", self.id)
        self.log(f"started {self.id}")

    def refresh_token(self):
        out = self.client.create_microvm_auth_token(
            microvmIdentifier=self.id, expirationInMinutes=60, allowedPorts=[{"port": 8080}]
        )
        self.token, self.expires = out["authToken"]["X-aws-proxy-auth"], time.time() + 55 * 60

    def exec(self, code):
        if self.id is None:
            self.start()
        if time.time() > self.expires:
            self.refresh_token()
        with tracer.start_as_current_span("sandbox.exec") as span:
            t0 = time.perf_counter()
            r = requests.post(f"{self.url}/exec", json={"code": code},
                                headers={"X-aws-proxy-auth": self.token}, timeout=120)
            r.raise_for_status()
            result = r.json()
            total = time.perf_counter() - t0
            span.set_attributes({
                "microvm.id": self.id,
                "sandbox.code_chars": len(code),
                "sandbox.exec_seconds": result["seconds"],
                "sandbox.wait_seconds": round(total - result["seconds"], 3),
                "sandbox.error": bool(result["error"]),
            })
        self.log(f"ran on {self.id}, {result['seconds']:.2f}s running code, {total:.2f}s total")
        return result

    def close(self):
        if self.id:
            self.client.terminate_microvm(microvmIdentifier=self.id)
            self.log(f"terminated {self.id}")
