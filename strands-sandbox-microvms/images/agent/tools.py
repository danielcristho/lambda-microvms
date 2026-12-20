"""Tools the agent can call."""

from strands import tool

from sandbox import Sandbox

import os

sandbox = Sandbox(os.environ.get("AWS_REGION", "us-east-1"))


@tool
def run_python(code: str) -> str:
    """Run Python code in an isolated sandbox and return what it printed.

    Variables persist between calls. pandas and numpy are installed.
    The sandbox has no internet access, and each call stops after 30 seconds.
    Use print() to see results.

    Args:
        code: Python source to execute.
    """
    result = sandbox.exec(code)
    return result["output"] + (f"\nError:\n{result['error']}" if result["error"] else "")
