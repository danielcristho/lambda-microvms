// microvm builds a MicroVM image with its build role, execution role, and log group.
package microvm

import (
	"fmt"
	"sort"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/jsii-runtime-go"
)

type ImageProps struct {
	Name        string
	Description string
	Dir         string
	MemoryMiB   float64
	Env         map[string]*string
	Terminate   bool
}

type Image struct {
	Image         awslambda.CfnMicrovmImage
	ExecutionRole awsiam.Role
	LogGroup      awslogs.LogGroup
}

func NewImage(stack awscdk.Stack, p ImageProps) *Image {
	code := awss3assets.NewAsset(stack, jsii.String("ImageCode"), &awss3assets.AssetProps{Path: &p.Dir})
	logGroup := awslogs.NewLogGroup(stack, jsii.String("Logs"), &awslogs.LogGroupProps{
		LogGroupName:  jsii.String("/aws/lambda-microvms/" + p.Name),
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

	env := []any{}
	keys := make([]string, 0, len(p.Env))
	for k := range p.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys) // no diff on every synth
	for _, k := range keys {
		env = append(env, &awslambda.CfnMicrovmImage_EnvironmentVariableProperty{Key: jsii.String(k), Value: p.Env[k]})
	}

	hooks := &awslambda.CfnMicrovmImage_HooksProperty{
		Port: jsii.Number(9000),
		MicrovmImageHooks: &awslambda.CfnMicrovmImage_MicrovmImageHooksProperty{
			Ready:                    jsii.String("ENABLED"),
			ReadyTimeoutInSeconds:    jsii.Number(120),
			Validate:                 jsii.String("ENABLED"),
			ValidateTimeoutInSeconds: jsii.Number(120),
		},
	}
	if p.Terminate {
		hooks.MicrovmHooks = &awslambda.CfnMicrovmImage_MicrovmHooksProperty{
			Terminate:                 jsii.String("ENABLED"),
			TerminateTimeoutInSeconds: jsii.Number(10),
		}
	}

	image := awslambda.NewCfnMicrovmImage(stack, jsii.String("Image"), &awslambda.CfnMicrovmImageProps{
		Name:             &p.Name,
		Description:      &p.Description,
		BaseImageArn:     jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:microvm-image:al2023-1", *stack.Region())),
		BaseImageVersion: jsii.String("4"),
		BuildRoleArn:     buildRole.RoleArn(),
		CodeArtifact:     &awslambda.CfnMicrovmImage_CodeArtifactProperty{Uri: code.S3ObjectUrl()},
		CpuConfigurations: &[]any{
			&awslambda.CfnMicrovmImage_CpuConfigurationProperty{Architecture: jsii.String("ARM_64")},
		},
		Resources: &[]any{
			&awslambda.CfnMicrovmImage_ResourcesProperty{MinimumMemoryInMiB: jsii.Number(p.MemoryMiB)},
		},
		EgressNetworkConnectors: jsii.Strings(fmt.Sprintf("arn:aws:lambda:%s:aws:network-connector:aws-network-connector:INTERNET_EGRESS", *stack.Region())),
		Hooks:                   hooks,
		Logging: &awslambda.CfnMicrovmImage_LoggingProperty{
			CloudWatch: &awslambda.CfnMicrovmImage_CloudWatchLoggingProperty{LogGroup: logGroup.LogGroupName()},
		},
		AdditionalOsCapabilities: &[]*string{},
		EnvironmentVariables:     &env,
	})
	image.AddPropertyOverride(jsii.String("AdditionalOsCapabilities"), &[]any{})

	return &Image{Image: image, ExecutionRole: executionRole, LogGroup: logGroup}
}
