# GitHub Actions runners on Lambda MicroVMs

Runs each GitHub Actions job in its own Lambda MicroVM. A webhook Function starts a MicroVM with a just-in-time runner token. The same workflow also runs on CodeBuild with Lambda MicroVM compute and on a GitHub-hosted runner, so the three can be compared.

## Layout

| Path | What it is |
|---|---|
| `github-runner-microvms.go` | CDK stack: webhook Function URL, runner image, secret, CodeBuild project |
| `cmd/webhook` | Receives `workflow_job` events and starts a MicroVM |
| `cmd/agent` | Runner image: Dockerfile and a Go agent that starts the runner |
| `../.github/workflows/microvm-ci.yml` | Test workflow on all three runners |
| `measure.jq` | Queue time and job duration per runner |

## Requirements

- AWS CLI v2 with the `lambda-microvms` commands, AWS CDK CLI, Go 1.26
- `just`, `jq`, and the GitHub CLI (`gh`)
- A fine-grained GitHub token with repository Administration read and write

## Setup

```sh
cp .env.example .env     # set GITHUB_OWNER, GITHUB_REPO, AWS_REGION
just deploy
just secret              # store the GitHub token
just webhook-info        # paste these values into GitHub > Settings > Webhooks
just codebuild-auth      # give CodeBuild the same token
```

## Run

```sh
just runs 10             # trigger the workflow 10 times
just measure             # queue time and job duration per runner
just logs                # runner logs
```

## Clean up

```sh
just destroy
```

Blog post: [MicroVMs as GitHub Actions Runners: DIY vs. CodeBuild](https://danielcristho.site/blog/lambda-microvms-as-github-actions/)
