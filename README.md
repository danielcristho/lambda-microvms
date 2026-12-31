# Exploring MicroVMs on AWS Lambda

Have you ever heard of MicroVMs or technologies like [Firecracker](https://firecracker-microvm.github.io)?

MicroVM (micro virtual machine) is a lightweight VM that boots in milliseconds, uses little memory, and runs its own guest kernel. One popular MicroVM implementation is Firecracker, an open-source VMM developed by [AWS](https://aws.amazon.com/blogs/aws/firecracker-lightweight-virtualization-for-serverless-computing/
) to create and manage lightweight microVMs.

AWS just launched a new product called Lambda MicroVMs in July 2026. You can read more about it here: [AWS announcement](https://aws.amazon.com/blogs/compute/announcing-lambda-microvms-serverless-compute-environments-with-vm-level-isolation-and-near-instant-startup/).

This repo is a bunch of implementations for AWS Lambda MicroVMs.

## Projects

Each directory is its own CDK app (Go) and its own blog post. The series is also on [AWS Builder Center](https://builder.aws.com/content/3Ngufson0sVfb0or29NzLxjn9mq/lambda-functions-vs-microvms-the-good-the-bad-and-the-trade-offs).

| # | Project | What it does | Blog post |
|---|---------|--------------|-----------|
| 1 | **[Functions vs. MicroVMs](./functions-microvms-benchmarking/)** | Benchmarks Lambda Functions and Lambda MicroVMs in Go: cold start, warm latency, concurrency, DynamoDB, and idle behavior | [Lambda Functions vs. MicroVMs: The Good, the Bad, and the Trade-offs](https://danielcristho.site/blog/lambda-functions-microvms/) |
| 2 | **[GitHub Actions Runners](./github-runner-microvms/)** | Runs GitHub Actions jobs on Lambda MicroVMs, one MicroVM per job, and compares a DIY runner, CodeBuild on Lambda MicroVM, and a GitHub-hosted runner | [MicroVMs as GitHub Actions Runners: DIY vs. CodeBuild](https://danielcristho.site/blog/lambda-microvms-as-github-actions/) |
| 3 | **[Strands Agent Sandboxes](./strands-sandbox-microvms/)** | A Strands agent on Amazon Bedrock that runs its Python code in a Lambda MicroVM, one sandbox per chat with no internet access | [MicroVMs as AI Agent Sandboxes: Strands Agents and Bedrock](https://danielcristho.site/blog/lambda-agent-sandboxes/) |
| 4 | **[Flet Chatroom](./flet-chatroom-microvms/)** | A chatroom with groups, file sharing, and a tic-tac-toe game. Each room runs in its own Lambda MicroVM over WebSockets, with a static Flet frontend on Amplify | [MicroVMs: Creating Stateful Chatrooms and Multiplayer Games](https://danielcristho.site/blog/lambda-chatroom-games/) |

## Stack

| Infrastructure | Services and tools |
|---|---|
| AWS CDK (Go) | Amazon DynamoDB |
| AWS Lambda | Amazon Bedrock |
| Lambda MicroVMs | GitHub Actions |
| AWS CodeBuild | Strands Agents |

## Requirements

- [AWS CLI v2](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html), a version with the `lambda-microvms` commands
- [AWS CDK CLI](https://docs.aws.amazon.com/cdk/v2/guide/getting-started.html) and [Go](https://go.dev/dl/) 1.26
- [`just`](https://github.com/casey/just) and [`jq`](https://jqlang.org/)
- [`uv`](https://docs.astral.sh/uv/) for the Python agent, and the [GitHub CLI](https://cli.github.com/) for the runner timing script

Each project creates real AWS resources. Every folder has a `justfile`: `just deploy` to bring it up, `just destroy` when you're done. Image versions keep costing storage until you delete them, even with no MicroVM running.
