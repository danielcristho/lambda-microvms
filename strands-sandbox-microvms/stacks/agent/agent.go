// Package agent builds the MicroVM image that runs the Strands agent.
package agent

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"

	"strands-sandbox-microvms/stacks/microvm"
)

type Props struct {
	awscdk.StackProps
	Sandbox      *microvm.Image
	ConnectorArn *string
	ModelID      string
}

type Stack struct {
	awscdk.Stack
	Image *microvm.Image
}

func New(scope constructs.Construct, id string, props *Props) *Stack {
	stack := awscdk.NewStack(scope, &id, &props.StackProps)

	// X-Ray writes the agent's spans here; it does not create the log group itself.
	spans := awslogs.NewLogGroup(stack, jsii.String("Spans"), &awslogs.LogGroupProps{
		LogGroupName:  jsii.String("/strands-sandbox/spans"),
		Retention:     awslogs.RetentionDays_ONE_WEEK,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	image := microvm.NewImage(stack, microvm.ImageProps{
		Name:        "strands-agent",
		Description: "Strands agent that runs its code in a sandbox MicroVM",
		Dir:         "images/agent",
		MemoryMiB:   2048,
		Terminate:   true,
		Env: map[string]*string{
			"MODEL_ID":           &props.ModelID,
			"SANDBOX_IMAGE_ARN":  props.Sandbox.Image.AttrImageArn(),
			"SANDBOX_ROLE_ARN":   props.Sandbox.ExecutionRole.RoleArn(),
			"SANDBOX_CONNECTOR":  props.ConnectorArn,
			"SANDBOX_LOG_GROUP":  props.Sandbox.LogGroup.LogGroupName(),
			"AWS_REGION":         stack.Region(),
			"OTEL_SERVICE_NAME":  jsii.String("strands-agent"),
			"OTEL_PYTHON_DISTRO": jsii.String("aws_distro"),
			// ADOT signs requests to the X-Ray OTLP endpoint with the execution role (SigV4).
			"OTEL_PYTHON_CONFIGURATOR":           jsii.String("aws_configurator"),
			"OTEL_EXPORTER_OTLP_PROTOCOL":        jsii.String("http/protobuf"),
			"OTEL_TRACES_EXPORTER":               jsii.String("otlp"),
			"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": jsii.String(fmt.Sprintf("https://xray.%s.amazonaws.com/v1/traces", *stack.Region())),
			"OTEL_EXPORTER_OTLP_TRACES_HEADERS":  jsii.String("x-aws-log-group=/strands-sandbox/spans,x-aws-log-stream=agent"),
			"OTEL_METRICS_EXPORTER":              jsii.String("none"),
			"OTEL_LOGS_EXPORTER":                 jsii.String("none"),
			// Gradio's own HTTP traffic (page loads, heartbeats) would bury the agent spans.
			"OTEL_PYTHON_DISABLED_INSTRUMENTATIONS": jsii.String("fastapi,starlette,asgi,httpx"),
			"GRADIO_ANALYTICS_ENABLED":              jsii.String("False"),
		},
	})

	role := image.ExecutionRole
	allow := func(resources []*string, actions ...string) {
		role.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings(actions...),
			Resources: &resources,
		}))
	}
	allow([]*string{
		jsii.String("arn:aws:bedrock:*::foundation-model/*"),
		jsii.String(fmt.Sprintf("arn:aws:bedrock:*:%s:inference-profile/*", *stack.Account())),
	}, "bedrock:InvokeModel", "bedrock:InvokeModelWithResponseStream")
	// Only the sandbox image: start one, get a token for it, terminate it.
	allow([]*string{props.Sandbox.Image.AttrImageArn()},
		"lambda:RunMicrovm", "lambda:CreateMicrovmAuthToken", "lambda:TerminateMicrovm")
	allow([]*string{props.ConnectorArn,
		jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:network-connector:aws-network-connector:*", *stack.Region()))},
		"lambda:PassNetworkConnector")
	props.Sandbox.ExecutionRole.GrantPassRole(role)
	allow([]*string{jsii.String("*")}, "xray:PutTraceSegments")
	spans.GrantWrite(role)

	awscdk.NewCfnOutput(stack, jsii.String("SpansLogGroup"), &awscdk.CfnOutputProps{Value: spans.LogGroupName()})
	awscdk.NewCfnOutput(stack, jsii.String("AgentLogGroup"), &awscdk.CfnOutputProps{Value: image.LogGroup.LogGroupName()})
	return &Stack{Stack: stack, Image: image}
}
