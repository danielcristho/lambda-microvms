// Package api gives signed-in users rooms, invites, and the endpoint/token for each room's MicroVM.
package api

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2authorizers"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2integrations"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"

	"flet-chatroom-microvms/stacks/microvm"
)

type Props struct {
	awscdk.StackProps
	Room   *microvm.Image
	Pool   awscognito.IUserPool
	Client awscognito.IUserPoolClient
}

func New(scope constructs.Construct, id string, props *Props) awscdk.Stack {
	stack := awscdk.NewStack(scope, &id, &props.StackProps)

	table := awsdynamodb.NewTable(stack, jsii.String("Rooms"), &awsdynamodb.TableProps{
		PartitionKey:  &awsdynamodb.Attribute{Name: jsii.String("pk"), Type: awsdynamodb.AttributeType_STRING},
		SortKey:       &awsdynamodb.Attribute{Name: jsii.String("sk"), Type: awsdynamodb.AttributeType_STRING},
		BillingMode:   awsdynamodb.BillingMode_PAY_PER_REQUEST,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	fn := awslambda.NewFunction(stack, jsii.String("Api"), &awslambda.FunctionProps{
		Runtime:      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture: awslambda.Architecture_ARM_64(),
		Handler:      jsii.String("bootstrap"),
		Code:         awslambda.Code_FromAsset(jsii.String("build/api"), nil),
		MemorySize:   jsii.Number(256),
		Timeout:      awscdk.Duration_Seconds(jsii.Number(29)), // HTTP API limit
		LogGroup: awslogs.NewLogGroup(stack, jsii.String("Logs"), &awslogs.LogGroupProps{
			Retention:     awslogs.RetentionDays_ONE_WEEK,
			RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
		}),
		Environment: &map[string]*string{
			"ROOM_IMAGE_ARN": props.Room.Image.AttrImageArn(),
			"ROOM_ROLE_ARN":  props.Room.ExecutionRole.RoleArn(),
			"ROOM_LOG_GROUP": props.Room.LogGroup.LogGroupName(),
			"ROOMS_TABLE":    table.TableName(),
		},
	})
	table.GrantReadWriteData(fn)
	props.Room.ExecutionRole.GrantPassRole(fn.Role())
	fn.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("lambda:RunMicrovm", "lambda:GetMicrovm", "lambda:CreateMicrovmAuthToken"),
		Resources: &[]*string{props.Room.Image.AttrImageArn()},
	}))
	fn.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("lambda:ListMicrovms"),
		Resources: jsii.Strings("*"),
	}))
	fn.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("lambda:PassNetworkConnector"),
		Resources: jsii.Strings(fmt.Sprintf("arn:aws:lambda:%s:aws:network-connector:aws-network-connector:*", *stack.Region())),
	}))

	// API Gateway checks the Cognito ID token, the Lambda only reads the claims.
	httpApi := awsapigatewayv2.NewHttpApi(stack, jsii.String("Http"), &awsapigatewayv2.HttpApiProps{
		CorsPreflight: &awsapigatewayv2.CorsPreflightOptions{
			AllowOrigins: jsii.Strings("*"), // Change this in production.
			AllowHeaders: jsii.Strings("authorization", "content-type"),
			AllowMethods: &[]awsapigatewayv2.CorsHttpMethod{
				awsapigatewayv2.CorsHttpMethod_GET,
				awsapigatewayv2.CorsHttpMethod_POST,
			},
		},
	})
	authorizer := awsapigatewayv2authorizers.NewHttpUserPoolAuthorizer(jsii.String("Cognito"), props.Pool,
		&awsapigatewayv2authorizers.HttpUserPoolAuthorizerProps{UserPoolClients: &[]awscognito.IUserPoolClient{props.Client}})
	integration := awsapigatewayv2integrations.NewHttpLambdaIntegration(jsii.String("ApiInt"), fn, nil)

	add := func(path string, method awsapigatewayv2.HttpMethod) {
		httpApi.AddRoutes(&awsapigatewayv2.AddRoutesOptions{
			Path:        jsii.String(path),
			Methods:     &[]awsapigatewayv2.HttpMethod{method},
			Integration: integration,
			Authorizer:  authorizer,
		})
	}
	add("/lobby/join", awsapigatewayv2.HttpMethod_POST)
	add("/groups", awsapigatewayv2.HttpMethod_GET)
	add("/groups", awsapigatewayv2.HttpMethod_POST)
	add("/groups/{id}/invite", awsapigatewayv2.HttpMethod_POST)
	add("/groups/{id}/join", awsapigatewayv2.HttpMethod_POST)

	awscdk.NewCfnOutput(stack, jsii.String("ApiUrl"), &awscdk.CfnOutputProps{Value: httpApi.ApiEndpoint()})
	return stack
}
