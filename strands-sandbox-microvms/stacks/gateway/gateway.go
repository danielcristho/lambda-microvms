// Package gateway puts a password-protected Lambda Function URL in front of the agent MicroVMs.
package gateway

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/aws-cdk-go/awscdk/v2/awssecretsmanager"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"

	"strands-sandbox-microvms/stacks/microvm"
)

type Props struct {
	awscdk.StackProps
	Agent *microvm.Image
}

func New(scope constructs.Construct, id string, props *Props) awscdk.Stack {
	stack := awscdk.NewStack(scope, &id, &props.StackProps)

	password := awssecretsmanager.NewSecret(stack, jsii.String("Password"), &awssecretsmanager.SecretProps{
		Description: jsii.String("Password for the Strands agent gateway"),
		GenerateSecretString: &awssecretsmanager.SecretStringGenerator{
			PasswordLength:     jsii.Number(24),
			ExcludePunctuation: jsii.Bool(true),
		},
	})

	fn := awslambda.NewFunction(stack, jsii.String("Gateway"), &awslambda.FunctionProps{
		Runtime:      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture: awslambda.Architecture_ARM_64(),
		Handler:      jsii.String("bootstrap"),
		Code:         awslambda.Code_FromAsset(jsii.String("build/gateway"), nil),
		MemorySize:   jsii.Number(256),
		Timeout:      awscdk.Duration_Minutes(jsii.Number(10)),
		LogGroup: awslogs.NewLogGroup(stack, jsii.String("Logs"), &awslogs.LogGroupProps{
			Retention:     awslogs.RetentionDays_ONE_WEEK,
			RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
		}),
		Environment: &map[string]*string{
			"PASSWORD_SECRET_ARN": password.SecretArn(),
			"AGENT_IMAGE_ARN":     props.Agent.Image.AttrImageArn(),
			"AGENT_ROLE_ARN":      props.Agent.ExecutionRole.RoleArn(),
			"AGENT_LOG_GROUP":     props.Agent.LogGroup.LogGroupName(),
		},
	})
	url := fn.AddFunctionUrl(&awslambda.FunctionUrlOptions{
		AuthType:   awslambda.FunctionUrlAuthType_NONE,
		InvokeMode: awslambda.InvokeMode_RESPONSE_STREAM,
	})

	password.GrantRead(fn, nil)
	props.Agent.ExecutionRole.GrantPassRole(fn.Role())
	allow := func(resources []*string, actions ...string) {
		fn.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings(actions...),
			Resources: &resources,
		}))
	}
	allow([]*string{props.Agent.Image.AttrImageArn()},
		"lambda:RunMicrovm", "lambda:GetMicrovm", "lambda:CreateMicrovmAuthToken")
	allow([]*string{jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:network-connector:aws-network-connector:*", *stack.Region()))},
		"lambda:PassNetworkConnector")

	awscdk.NewCfnOutput(stack, jsii.String("GatewayUrl"), &awscdk.CfnOutputProps{Value: url.Url()})
	awscdk.NewCfnOutput(stack, jsii.String("PasswordSecretArn"), &awscdk.CfnOutputProps{Value: password.SecretArn()})
	return stack
}
