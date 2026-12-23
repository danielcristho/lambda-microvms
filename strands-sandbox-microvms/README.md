# Strands agent with a MicroVM sandbox

A Strands agent on Amazon Bedrock (Nova Pro) that runs its Python code in a Lambda MicroVM. Each chat gets its own sandbox MicroVM with no internet access and a 30-second limit per run. A Lambda gateway with a password sits in front.

## Stacks

| Stack | Folder | What it creates |
|---|---|---|
| `sandbox-network-stack` | `stacks/network` | VPC with no NAT or internet gateway, and a VPC egress connector |
| `sandbox-image-stack` | `stacks/sandbox` | Sandbox image (`images/sandbox`): Python 3.14, pandas, numpy |
| `agent-stack` | `stacks/agent` | Agent image (`images/agent`): Gradio, Strands, OpenTelemetry |
| `gateway-stack` | `stacks/gateway` | Lambda Function URL (`cmd/gateway`) and the password secret |

## Requirements

- AWS account with access to Amazon Nova Pro in Bedrock (`us-east-1`)
- AWS CLI v2 with the `lambda-microvms` commands, AWS CDK CLI, Go 1.26
- `just` and `jq`

## Run

```sh
just deploy     # build the gateway, deploy all four stacks (several minutes)
just url        # gateway URL, open it in a browser
just password   # password for the login page
just logs       # agent MicroVM logs
```

Traces go to the `/strands-sandbox/spans` log group. Use CloudWatch Logs Insights to read them.

## Clean up

Terminate any running or suspended MicroVM first. An image in use fails to delete.

```sh
aws lambda-microvms list-microvms --region us-east-1
just destroy
```

## Config

- Region and model ID: `main.go`
- System prompt: `images/agent/server.py`
- Tool description: `images/agent/tools.py`

Blog post: [MicroVMs as AI Agent Sandboxes: Strands Agents and Bedrock](https://danielcristho.site/blog/lambda-agent-sandboxes/)
