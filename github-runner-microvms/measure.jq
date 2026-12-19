# Summarize jobs from `just measure`: seconds per runner (GitHub timestamps have 1 s resolution).
def secs(a; b): (b | fromdateiso8601) - (a | fromdateiso8601);
def pct(p): sort | .[(length - 1) * p | floor];
def row(f): [(map(f) | pct(0.5)), (map(f) | pct(0.95))];

(["runner", "n", "queue p50", "queue p95", "job p50", "job p95"] | @tsv),
(group_by(.runner)[]
  | [.[0].runner, length] + row(secs(.created_at; .started_at)) + row(secs(.started_at; .completed_at))
  | @tsv),
"",
(["runner", "step", "p50"] | @tsv),
(map(.runner as $r | .steps[] | {runner: $r, name, s: secs(.started_at; .completed_at)})
  | group_by([.runner, .name])[]
  | [.[0].runner, .[0].name, (map(.s) | pct(0.5))]
  | @tsv)
