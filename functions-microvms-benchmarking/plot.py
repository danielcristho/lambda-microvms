"""Turn benchmark results into charts: uv run plot.py [results.jsonl] [charts_dir]"""

import json
import sys
from collections import Counter, defaultdict
from pathlib import Path

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

PLATFORMS = {"function": ("Lambda Functions", "#e34948"), "microvm": ("Lambda MicroVMs", "#2a78d6")}
RUN_PER_SECOND = 0.0000276944 + 2 * 0.0000036667
SUSPEND_RESUME = 2 * (0.0038 + 0.00155)

plt.rcParams.update({
    "figure.figsize": (7, 4),
    "font.size": 11,
    "axes.spines.top": False,
    "axes.spines.right": False,
    "axes.edgecolor": "#999999",
    "axes.axisbelow": True,
    "grid.color": "#e5e5e5",
    "xtick.color": "#666666",
    "ytick.color": "#666666",
    "axes.labelcolor": "#666666",
    "legend.frameon": False,
})


def percentile(values, p):
    return float(np.percentile(values, p, method="inverted_cdf"))  # same as cmd/bench


def minutes(gap):
    """'1h0m0s' -> 60, the way Go prints durations."""
    total, number = 0.0, ""
    for ch in gap:
        if ch in "hms":
            total += float(number) * {"h": 60, "m": 1, "s": 1 / 60}[ch]
            number = ""
        else:
            number += ch
    return total


def load(path):
    """Successful trials, as trials[test][platform][param] -> list, and failures counted the same way."""
    trials = defaultdict(lambda: defaultdict(lambda: defaultdict(list)))
    failed = defaultdict(lambda: defaultdict(Counter))
    rows = [json.loads(line) for line in Path(path).read_text().splitlines()]
    ids = Counter(t["idBefore"] for t in rows if t.get("idBefore"))
    for t in rows:
        # An ID shared by several MicroVMs belongs to the snapshot: the first request
        # beat the /run hook that resets it. The logs show the state survived.
        if ids[t.get("idBefore")] > 1:
            t["stateKept"] = True
        if t.get("error"):
            failed[t["test"]][t["platform"]][t.get("param", "")] += 1
        else:
            trials[t["test"]][t["platform"]][t.get("param", "")].append(t)
    return trials, failed


def save(fig, ax, out, name, title, ylabel, xlabel=""):
    ax.set_title(title, loc="left", fontweight="bold", pad=14)
    ax.set_ylabel(ylabel)
    ax.set_xlabel(xlabel)
    ax.set_ylim(0, ax.get_ylim()[1] * 1.08)  # room for the labels on top
    ax.grid(True, axis="y")
    ax.tick_params(length=0)
    fig.tight_layout()
    fig.savefig(out / f"{name}.png", dpi=200)
    plt.close(fig)


def bar_values(ax, bars):
    ax.bar_label(bars, fmt="{:,.0f}", padding=3)


def cold(trials, out):
    fig, ax = plt.subplots()
    names = [p for p in PLATFORMS if trials.get(p)]
    for x, p in enumerate(names):
        label, color = PLATFORMS[p]
        value = percentile([t["latencyMs"] for t in trials[p][""]], 50)
        bar_values(ax, ax.bar(x, value, 0.45, color=color))
    ax.set_xticks(range(len(names)), [PLATFORMS[p][0] for p in names])
    ax.set_xlim(-0.7, len(names) - 0.3)
    save(fig, ax, out, "cold-start", "Cold start (p50)", "Latency (ms)")


def grouped(trials, params, labels, value, failed=None):
    """Bars per param, one per platform, with room above them for the legend.
    With failed, a bar whose requests were partly rejected says how many."""
    fig, ax = plt.subplots()
    for i, (p, (label, color)) in enumerate(PLATFORMS.items()):
        points = [(x, c) for x, c in enumerate(params) if trials[p][c]]
        bars = ax.bar([x + (i - 0.5) * 0.38 for x, _ in points],
                      [value(trials[p][c]) for _, c in points], 0.36, color=color, label=label)
        texts = []
        for _, c in points:
            n_failed = failed[p][c] if failed else 0
            text = f"{value(trials[p][c]):,.0f}"
            if n_failed:
                text += f"\n{n_failed / (n_failed + len(trials[p][c])):.0%} rejected"
            texts.append(text)
        ax.bar_label(bars, texts, padding=3, fontsize=9 if failed else None)
    ax.set_xticks(range(len(params)), labels)
    ax.margins(y=0.3)
    ax.legend()
    return fig, ax


def concurrency(trials, out, failed):
    params = sorted({c for p in trials.values() for c in p}, key=lambda c: int(c.removeprefix("c=")))
    fig, ax = grouped(trials, params, [c.removeprefix("c=") for c in params],
                      lambda ts: percentile([t["latencyMs"] for t in ts], 95), failed)
    save(fig, ax, out, "concurrency", "Latency under load (p95)", "Latency (ms)", "Concurrent requests")


def db(trials, out):
    fig, ax = grouped(trials, ["cold", "warm"], ["First request", "Warm"],
                      lambda ts: percentile([t.get("dbMs", 0) for t in ts], 50))
    save(fig, ax, out, "dynamodb", "DynamoDB read + update (p50)", "Latency (ms)")


def reuse(trials, out):
    """Filled marker: every environment kept its state. Hollow: at least one lost it."""
    fig, ax = plt.subplots()
    gaps = sorted({g for p in trials.values() for g in p}, key=minutes)
    lost = False
    for p, (label, color) in PLATFORMS.items():
        points = [(x, trials[p][g]) for x, g in enumerate(gaps) if trials[p][g]]
        xs = [x for x, _ in points]
        ys = [percentile([t["latencyMs"] - t["computeMs"] for t in ts], 50) for _, ts in points]
        ax.plot(xs, ys, color=color, lw=2, label=label)
        for x, y, (_, ts) in zip(xs, ys, points):
            kept = all(t["stateKept"] for t in ts)
            lost |= not kept
            ax.plot(x, y, "o", ms=8, mec=color, mew=2, mfc=color if kept else "white")
    if lost:
        ax.plot([], [], "o", ms=8, mec="#666666", mew=2, mfc="white", label="State lost")
    ax.set_xticks(range(len(gaps)), [f"{minutes(g):g}" for g in gaps])
    ax.margins(y=0.15)
    ax.legend()
    save(fig, ax, out, "idle", "First request after idle (p50)", "Latency (ms)", "Idle time (minutes)")


def cost(out):
    fig, ax = plt.subplots()
    color = PLATFORMS["microvm"][1]
    x = np.linspace(0, 15, 100)
    ax.plot(x, x * 60 * RUN_PER_SECOND * 100, color=color, lw=2, label="Keep running")
    ax.plot(x, np.full_like(x, SUSPEND_RESUME * 100), color=color, lw=2, ls="--", label="Suspend and resume")
    ax.set_xlim(0, 15)
    ax.legend()
    save(fig, ax, out, "idle-cost", "MicroVM idle cost, 2 GB (estimate)", "US cents", "Idle time (minutes)")


def main():
    if len(sys.argv) > 1:
        path = Path(sys.argv[1])
    else:
        files = sorted(Path("results").glob("*.jsonl"))
        if not files:
            sys.exit("no results yet: run just bench first")
        path = files[-1]
    out = Path(sys.argv[2] if len(sys.argv) > 2 else "charts")
    out.mkdir(parents=True, exist_ok=True)

    trials, failed = load(path)
    for name, draw in {"cold": cold, "concurrency": concurrency, "db": db, "reuse": reuse}.items():
        if name == "concurrency" and trials.get(name):
            draw(trials[name], out, failed[name])
        elif trials.get(name):
            draw(trials[name], out)
        else:
            print(f"skipped {name}: no results in {path}")
    cost(out)
    print(f"charts saved to {out}/")


if __name__ == "__main__":
    main()
