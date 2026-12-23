# Lambda Functions vs. MicroVMs benchmark

A Go benchmark that compares a Lambda Function and a Lambda MicroVM running the same handler: cold start, warm latency, concurrency, DynamoDB reads, and state after idle gaps. An EC2 instance in the same region runs the client.

## Layout

| Path | What it is |
|---|---|
| `functions-microvms-benchmarking.go` | CDK stack: Function, MicroVM image, DynamoDB table, S3 bucket, EC2 runner |
| `cmd/function`, `cmd/microvm` | Function handler and MicroVM server |
| `workload/` | Shared handler code |
| `cmd/bench` | Benchmark client |
| `plot.py` | Charts from the results |

## Requirements

- AWS CLI v2 with the `lambda-microvms` commands, AWS CDK CLI, Go 1.26
- `just`, `jq`, and `uv` (for `plot.py`)

## Run

```sh
just deploy              # test, build, deploy, load sample data into DynamoDB
just smoke               # quick check from your machine
just remote              # full benchmark on the EC2 runner (about 2 hours)
just remote-status       # progress of the EC2 run
just fetch               # download results from S3 into results/
just plot                # charts from the newest results
```

`just bench` runs the benchmark from your machine. Flags: `-tests`, `-launches`, `-requests`, `-reps`, `-gaps`.

## Clean up

```sh
just destroy
```

Blog post: [Lambda Functions vs. MicroVMs: The Good, the Bad, and the Trade-offs](https://danielcristho.site/blog/lambda-functions-microvms/)
