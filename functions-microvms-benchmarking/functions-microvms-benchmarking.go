package main

import (
	"fmt"
	"os"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsec2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

const (
	region    = "us-east-1"
	imageName = "functions-microvms-benchmarking"
	memoryMiB = 2048
)

type FunctionsMicrovmsBenchmarkingStackProps struct {
	awscdk.StackProps
}

func NewFunctionsMicrovmsBenchmarkingStack(scope constructs.Construct, id string, props *FunctionsMicrovmsBenchmarkingStackProps) awscdk.Stack {
	var sprops awscdk.StackProps
	if props != nil {
		sprops = props.StackProps
	}
	stack := awscdk.NewStack(scope, &id, &sprops)

	bucket := awss3.NewBucket(stack, jsii.String("Results"), &awss3.BucketProps{
		BlockPublicAccess: awss3.BlockPublicAccess_BLOCK_ALL(),
		EnforceSSL:        jsii.Bool(true),
		RemovalPolicy:     awscdk.RemovalPolicy_DESTROY,
		AutoDeleteObjects: jsii.Bool(true),
	})

	// Create a DynamoDB table to store the benchmark results
	table := awsdynamodb.NewTable(stack, jsii.String("Trials"), &awsdynamodb.TableProps{
		PartitionKey:  &awsdynamodb.Attribute{Name: jsii.String("run"), Type: awsdynamodb.AttributeType_STRING},
		SortKey:       &awsdynamodb.Attribute{Name: jsii.String("trial"), Type: awsdynamodb.AttributeType_STRING},
		BillingMode:   awsdynamodb.BillingMode_PAY_PER_REQUEST,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	// Sample table for the db test, seed from data/ProductCatalog.json.
	products := awsdynamodb.NewTable(stack, jsii.String("ProductCatalog"), &awsdynamodb.TableProps{
		PartitionKey:  &awsdynamodb.Attribute{Name: jsii.String("Id"), Type: awsdynamodb.AttributeType_NUMBER},
		BillingMode:   awsdynamodb.BillingMode_PAY_PER_REQUEST,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	function := awslambda.NewFunction(stack, jsii.String("Function"), &awslambda.FunctionProps{
		Runtime:      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture: awslambda.Architecture_ARM_64(),
		Handler:      jsii.String("bootstrap"),
		Code:         awslambda.Code_FromAsset(jsii.String("build/function"), nil),
		MemorySize:   jsii.Number(memoryMiB),
		Timeout:      awscdk.Duration_Seconds(jsii.Number(30)),
		LogGroup:     newLogGroup(stack, "FunctionLogs", nil),
	})

	code := awss3assets.NewAsset(stack, jsii.String("MicrovmCode"), &awss3assets.AssetProps{
		Path: jsii.String("build/microvm"),
	})
	logGroup := newLogGroup(stack, "MicrovmLogs", jsii.String("/aws/lambda-microvms/"+imageName))
	writeLogs := awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("logs:CreateLogStream", "logs:PutLogEvents"),
		Resources: &[]*string{logGroup.LogGroupArn()},
	})

	buildRole := newMicrovmRole(stack, "MicrovmBuildRole", writeLogs,
		awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings("s3:GetObject"),
			Resources: &[]*string{code.Bucket().ArnForObjects(code.S3ObjectKey())},
		}))
	executionRole := newMicrovmRole(stack, "MicrovmExecutionRole", writeLogs)
	products.GrantReadWriteData(function)
	products.GrantReadWriteData(executionRole)

	image := awslambda.NewCfnMicrovmImage(stack, jsii.String("MicrovmImage"), &awslambda.CfnMicrovmImageProps{
		Name:         jsii.String(imageName),
		Description:  jsii.String("Go benchmark server compared against Lambda Functions"),
		BaseImageArn: jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:microvm-image:al2023-1", region)),
		// BaseImageArn:     jsii.String(fmt.Sprintf("arn:aws:lambda:%s:aws:microvm-image:al2023-minimal", region)),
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
				ReadyTimeoutInSeconds:    jsii.Number(60),
				Validate:                 jsii.String("ENABLED"),
				ValidateTimeoutInSeconds: jsii.Number(60),
			},
			MicrovmHooks: &awslambda.CfnMicrovmImage_MicrovmHooksProperty{
				Run:                 jsii.String("ENABLED"),
				RunTimeoutInSeconds: jsii.Number(5),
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

	vpc := awsec2.NewVpc(stack, jsii.String("Vpc"), &awsec2.VpcProps{
		MaxAzs:      jsii.Number(1),
		NatGateways: jsii.Number(0),
		SubnetConfiguration: &[]*awsec2.SubnetConfiguration{
			{Name: jsii.String("public"), SubnetType: awsec2.SubnetType_PUBLIC},
		},
	})
	runner := awsec2.NewInstance(stack, jsii.String("Runner"), &awsec2.InstanceProps{
		Vpc:                   vpc,
		InstanceType:          awsec2.NewInstanceType(jsii.String("t4g.nano")),
		MachineImage:          awsec2.MachineImage_LatestAmazonLinux2023(&awsec2.AmazonLinux2023ImageSsmParameterProps{CpuType: awsec2.AmazonLinuxCpuType_ARM_64}),
		SsmSessionPermissions: jsii.Bool(true),
		RequireImdsv2:         jsii.Bool(true),
	})
	bucket.GrantReadWrite(runner, nil)
	table.GrantWriteData(runner)
	executionRole.GrantPassRole(runner.Role())
	function.GrantInvoke(runner)
	allow := func(resource *string, actions ...string) {
		runner.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings(actions...),
			Resources: &[]*string{resource},
		}))
	}
	allow(function.FunctionArn(), "lambda:GetFunction", "lambda:UpdateFunctionConfiguration")
	allow(image.AttrImageArn(), "lambda:RunMicrovm", "lambda:GetMicrovm", "lambda:CreateMicrovmAuthToken",
		"lambda:SuspendMicrovm", "lambda:ResumeMicrovm", "lambda:TerminateMicrovm")
	allow(jsii.String("*"), "lambda:PassNetworkConnector")

	for name, value := range map[string]*string{
		"RunnerId":         runner.InstanceId(),
		"BucketName":       bucket.BucketName(),
		"TableName":        table.TableName(),
		"ProductTable":     products.TableName(),
		"FunctionName":     function.FunctionName(),
		"ImageArn":         image.AttrImageArn(),
		"ExecutionRoleArn": executionRole.RoleArn(),
		"MicrovmLogGroup":  logGroup.LogGroupName(),
	} {
		awscdk.NewCfnOutput(stack, jsii.String(name), &awscdk.CfnOutputProps{Value: value})
	}

	return stack
}

func newLogGroup(scope constructs.Construct, id string, name *string) awslogs.LogGroup {
	return awslogs.NewLogGroup(scope, &id, &awslogs.LogGroupProps{
		LogGroupName:  name,
		Retention:     awslogs.RetentionDays_ONE_WEEK,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})
}

func newMicrovmRole(stack awscdk.Stack, id string, statements ...awsiam.PolicyStatement) awsiam.Role {
	return awsiam.NewRole(stack, &id, &awsiam.RoleProps{
		AssumedBy: awsiam.NewServicePrincipal(jsii.String("lambda.amazonaws.com"), &awsiam.ServicePrincipalOpts{
			Conditions: &map[string]any{
				"StringEquals": map[string]any{"aws:SourceAccount": stack.Account()},
			},
		}),
		InlinePolicies: &map[string]awsiam.PolicyDocument{
			"microvm": awsiam.NewPolicyDocument(&awsiam.PolicyDocumentProps{Statements: &statements}),
		},
	})
}

func main() {
	defer jsii.Close()

	app := awscdk.NewApp(nil)

	NewFunctionsMicrovmsBenchmarkingStack(app, "FunctionsMicrovmsBenchmarkingStack", &FunctionsMicrovmsBenchmarkingStackProps{
		awscdk.StackProps{
			Env: &awscdk.Environment{
				Account: jsii.String(os.Getenv("CDK_DEFAULT_ACCOUNT")),
				Region:  jsii.String(region),
			},
		},
	})

	app.Synth(nil)
}
