package main

import (
	"os"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"

	"strands-sandbox-microvms/stacks/agent"
	"strands-sandbox-microvms/stacks/gateway"
	"strands-sandbox-microvms/stacks/network"
	"strands-sandbox-microvms/stacks/sandbox"
)

func main() {
	defer jsii.Close()
	app := awscdk.NewApp(nil)
	env := awscdk.StackProps{Env: &awscdk.Environment{
		Account: jsii.String(os.Getenv("CDK_DEFAULT_ACCOUNT")),
		Region:  jsii.String("us-east-1"),
	}}

	net := network.New(app, "sandbox-network-stack", &env)
	box := sandbox.New(app, "sandbox-image-stack", &env)
	ag := agent.New(app, "agent-stack", &agent.Props{
		StackProps:   env,
		Sandbox:      box.Image,
		ConnectorArn: net.ConnectorArn,
		ModelID:      "global.anthropic.claude-haiku-4-5-20251001-v1:0", // Use a bedrock model.
	})
	gateway.New(app, "gateway-stack", &gateway.Props{StackProps: env, Agent: ag.Image})

	app.Synth(nil)
}
