"""Imported by the warm kernel before the snapshot, so `llm` is already in memory."""

import os
import time

from llama_cpp import Llama

t0 = time.perf_counter()
llm = Llama(
    model_path=os.environ["QWEN_MODEL"],
    n_ctx=2048,
    n_threads=os.cpu_count(),
    use_mmap=False,
    verbose=False,
)
load_seconds = time.perf_counter() - t0


def ask(prompt, max_tokens=256):
    """Stream an answer and return (text, seconds to first token, tokens per second)."""
    start = time.perf_counter()
    first = None
    parts = []
    for chunk in llm.create_chat_completion(
        messages=[{"role": "user", "content": prompt}], max_tokens=max_tokens, stream=True
    ):
        piece = chunk["choices"][0]["delta"].get("content")
        if not piece:
            continue
        first = first or time.perf_counter() - start
        parts.append(piece)
        print(piece, end="", flush=True)
    total = time.perf_counter() - start
    tps = len(parts) / (total - first) if first and total > first else 0.0
    print(f"\n\n[first token {first or 0:.2f}s, {tps:.1f} tok/s]")
    return "".join(parts), first, tps
