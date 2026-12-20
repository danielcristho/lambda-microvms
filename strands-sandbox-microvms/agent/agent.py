"""A Strands agent whose run_python tool executes code in a Lambda MicroVM.

One MicroVM per chat session. The idle policy suspends it between turns and
resumes it on the next request, so variables survive while compute stops.
"""

import os
import time

import boto3
import requests
from strands import Agent, tool
from strands.models import BedrockModel

REGION = os.environ.get("AWS_REGION", "us-east-1")
microvms = boto3.client("lambda-microvms", region_name=REGION)
session = {"id": None, "endpoint": None, "token": None, "expires": 0.0}


def sandbox():
    """Start the session's MicroVM on first use and keep a fresh auth token."""
    if session["id"] is None:
        vm = microvms.run_microvm(
            imageIdentifier=os.environ["IMAGE_ARN"],
            imageVersion=os.environ.get("IMAGE_VERSION", "1.0"),
            executionRoleArn=os.environ["EXECUTION_ROLE_ARN"],
            idlePolicy={"maxIdleDurationSeconds": 60, "suspendedDurationSeconds": 3600, "autoResumeEnabled": True},
        )
        session["id"], session["endpoint"] = vm["microvmId"], vm["endpoint"]
        print(f"[sandbox] started {session['id']}")
    if time.time() > session["expires"]:
        out = microvms.create_microvm_auth_token(
            microvmIdentifier=session["id"], expirationInMinutes=60, allowedPorts=[{"port": 8080}]
        )
        session["token"], session["expires"] = out["authToken"]["X-aws-proxy-auth"], time.time() + 55 * 60
    return f"https://{session['endpoint'].removeprefix('https://')}", session["token"]


@tool
def run_python(code: str) -> str:
    """Run Python code in an isolated sandbox and return what it printed.

    Variables persist between calls. pandas and numpy are installed. Use print() to see results.

    Args:
        code: Python source to execute.
    """
    url, token = sandbox()
    t0 = time.perf_counter()
    r = requests.post(f"{url}/exec", json={"code": code}, headers={"X-aws-proxy-auth": token}, timeout=120)
    r.raise_for_status()
    result = r.json()
    print(f"[sandbox] exec {time.perf_counter() - t0:.2f}s")
    return result["output"] + (f"\nError:\n{result['error']}" if result["error"] else "")


def main():
    model = BedrockModel(model_id=os.environ.get("MODEL_ID", "global.anthropic.claude-haiku-5-5"), region_name=REGION)
    agent = Agent(model=model, tools=[run_python],
                  system_prompt="You answer by writing and running Python with run_python. Keep code short.")
    try:
        while (prompt := input("\n> ").strip()) not in ("", "exit"):
            agent(prompt)
    except (EOFError, KeyboardInterrupt):
        pass
    finally:
        if session["id"]:
            microvms.terminate_microvm(microvmIdentifier=session["id"])
            print(f"\n[sandbox] terminated {session['id']}")


if __name__ == "__main__":
    main()
