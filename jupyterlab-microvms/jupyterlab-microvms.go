package main

import (
	"fmt"
	"os"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/jsii-runtime-go"
)

const (
	region    = "us-east-1"
	imageName = "jupyterlab-qwen"
	memoryMiB = 4096
)

func newStack(app awscdk.App) {
	stack := awscdk.NewStack(app, jsii.String("JupyterlabMicrovmsStack"), &awscdk.StackProps{
		Env: &awscdk.Environment{Account: jsii.String(os.Getenv("CDK_DEFAULT_ACCOUNT")), Region: jsii.String(region)},
	})

	code := awss3assets.NewAsset(stack, jsii.String("ImageCode"), &awss3assets.AssetProps{Path: jsii.String("image")})
	logGroup := awslogs.NewLogGroup(stack, jsii.String("Logs"), &awslogs.LogGroupProps{
		LogGroupName:  jsii.String("/aws/lambda-microvms/" + imageName),
		Retention:     awslogs.RetentionDays_ONE_WEEK,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})
	writeLogs := awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("logs:CreateLogStream", "logs:PutLogEvents"),
		Resources: &[]*string{logGroup.LogGroupArn()},
	})
	role := func(id string, statements ...awsiam.PolicyStatement) awsiam.Role {
		return awsiam.NewRole(stack, &id, &awsiam.RoleProps{
			AssumedBy: awsiam.NewServicePrincipal(jsii.String("lambda.amazonaws.com"), &awsiam.ServicePrincipalOpts{
				Conditions: &map[string]any{"StringEquals": map[string]any{"aws:SourceAccount": stack.Account()}},
			}),
			InlinePolicies: &map[string]awsiam.PolicyDocument{
				"microvm": awsiam.NewPolicyDocument(&awsiam.PolicyDocumentProps{Statements: &statements}),
			},
		})
	}
	buildRole := role("BuildRole", writeLogs, awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("s3:GetObject"),
		Resources: &[]*string{code.Bucket().ArnForObjects(code.S3ObjectKey())},
	}))
	executionRole := role("ExecutionRole", writeLogs)

	image := awslambda.NewCfnMicrovmImage(stack, jsii.String("Image"), &awslambda.CfnMicrovmImageProps{
		Name:             jsii.String(imageName),
		Description:      jsii.String("JupyterLab with Qwen loaded in a kernel before the snapshot"),
		BaseImageArn:     jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:microvm-image:al2023-1", region)),
		BaseImageVersion: jsii.String("4"),
		BuildRoleArn:     buildRole.RoleArn(),
		CodeArtifact:     &awslambda.CfnMicrovmImage_CodeArtifactProperty{Uri: code.S3ObjectUrl()},
		CpuConfigurations: &[]any{
			&awslambda.CfnMicrovmImage_CpuConfigurationProperty{Architecture: jsii.String("ARM_64")},
		},
		Resources: &[]any{
			&awslambda.CfnMicrovmImage_ResourcesProperty{MinimumMemoryInMiB: jsii.Number(memoryMiB)},
		},
		EgressNetworkConnectors: jsii.Strings(fmt.Sprintf("arn:aws:lambda:%s:aws:network-connector:aws-network-connector:INTERNET_EGRESS", region)),
		Hooks: &awslambda.CfnMicrovmImage_HooksProperty{
			Port: jsii.Number(9000),
			MicrovmImageHooks: &awslambda.CfnMicrovmImage_MicrovmImageHooksProperty{
				Ready:                    jsii.String("ENABLED"),
				ReadyTimeoutInSeconds:    jsii.Number(600),
				Validate:                 jsii.String("ENABLED"),
				ValidateTimeoutInSeconds: jsii.Number(300),
			},
			MicrovmHooks: &awslambda.CfnMicrovmImage_MicrovmHooksProperty{
				Run:                    jsii.String("ENABLED"),
				RunTimeoutInSeconds:    jsii.Number(5),
				Resume:                 jsii.String("ENABLED"),
				ResumeTimeoutInSeconds: jsii.Number(5),
			},
		},
		Logging: &awslambda.CfnMicrovmImage_LoggingProperty{
			CloudWatch: &awslambda.CfnMicrovmImage_CloudWatchLoggingProperty{LogGroup: logGroup.LogGroupName()},
		},
		AdditionalOsCapabilities: &[]*string{},
		EnvironmentVariables:     &[]any{},
	})

	image.AddPropertyOverride(jsii.String("AdditionalOsCapabilities"), &[]any{})
	image.AddPropertyOverride(jsii.String("EnvironmentVariables"), &[]any{})

	for name, value := range map[string]*string{
		"ImageArn":         image.AttrImageArn(),
		"ExecutionRoleArn": executionRole.RoleArn(),
		"LogGroup":         logGroup.LogGroupName(),
	} {
		awscdk.NewCfnOutput(stack, jsii.String(name), &awscdk.CfnOutputProps{Value: value})
	}
}

func main() {
	defer jsii.Close()
	app := awscdk.NewApp(nil)
	newStack(app)
	app.Synth(nil)
}
