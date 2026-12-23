# JupyterLab on a Lambda MicroVM

Experimental, no blog post. Runs JupyterLab in a Lambda MicroVM and serves it on `localhost:8888`. A local proxy adds the `X-aws-proxy-auth` header that browsers can't send and refreshes the token before it expires.

## Layout

| Path | What it is |
|---|---|
| `jupyterlab-microvms.go` | CDK stack: MicroVM image, roles, log group |
| `image/` | JupyterLab image with lifecycle hooks and a Qwen notebook helper |
| `cmd/open` | Starts or reconnects to a MicroVM and runs the local proxy |

## Requirements

- AWS CLI v2 with the `lambda-microvms` commands, AWS CDK CLI, Go 1.26
- `just` and `jq`

## Run

```sh
just deploy              # build the image
just open                # start a MicroVM, open http://localhost:8888
just list                # running and suspended MicroVMs
just reopen <id>         # reconnect to a MicroVM
just suspend <id>
just terminate <id>
just logs
```

## Clean up

Terminate the MicroVMs first, then:

```sh
just destroy
```
