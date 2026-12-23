// Package auth holds the Cognito user pool for sign up and sign in.
package auth

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

type Stack struct {
	awscdk.Stack
	Pool   awscognito.UserPool
	Client awscognito.UserPoolClient
}

func New(scope constructs.Construct, id string, props *awscdk.StackProps) *Stack {
	stack := awscdk.NewStack(scope, &id, props)

	autoConfirm := awslambda.NewFunction(stack, jsii.String("PreSignUp"), &awslambda.FunctionProps{
		Runtime:      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture: awslambda.Architecture_ARM_64(),
		Handler:      jsii.String("bootstrap"),
		Code:         awslambda.Code_FromAsset(jsii.String("build/presignup"), nil),
		MemorySize:   jsii.Number(128),
		LogGroup: awslogs.NewLogGroup(stack, jsii.String("PreSignUpLogs"), &awslogs.LogGroupProps{
			Retention:     awslogs.RetentionDays_ONE_WEEK,
			RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
		}),
	})

	pool := awscognito.NewUserPool(stack, jsii.String("Users"), &awscognito.UserPoolProps{
		SelfSignUpEnabled:   jsii.Bool(true),
		SignInAliases:       &awscognito.SignInAliases{Username: jsii.Bool(true)},
		SignInCaseSensitive: jsii.Bool(false),
		PasswordPolicy: &awscognito.PasswordPolicy{
			MinLength:        jsii.Number(8),
			RequireSymbols:   jsii.Bool(false),
			RequireUppercase: jsii.Bool(false),
		},
		AccountRecovery: awscognito.AccountRecovery_NONE,
		LambdaTriggers:  &awscognito.UserPoolTriggers{PreSignUp: autoConfirm},
		RemovalPolicy:   awscdk.RemovalPolicy_DESTROY,
	})
	client := pool.AddClient(jsii.String("Web"), &awscognito.UserPoolClientOptions{
		AuthFlows:      &awscognito.AuthFlow{UserPassword: jsii.Bool(true)},
		GenerateSecret: jsii.Bool(false), // public client, the browser calls Cognito
	})

	awscdk.NewCfnOutput(stack, jsii.String("UserPoolId"), &awscdk.CfnOutputProps{Value: pool.UserPoolId()})
	awscdk.NewCfnOutput(stack, jsii.String("ClientId"), &awscdk.CfnOutputProps{Value: client.UserPoolClientId()})
	return &Stack{Stack: stack, Pool: pool, Client: client}
}
