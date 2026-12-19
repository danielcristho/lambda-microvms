package main

import (
	"fmt"
	"os"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscodebuild"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/aws-cdk-go/awscdk/v2/awssecretsmanager"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

const (
	imageName        = "github-runner-microvms"
	codebuildProject = "microvm-ci"
	jitPrefix        = "github-runner-jit/"
	memoryMiB        = 4096
)

// Load configuration from environment variables.
var (
	region      = getenv("AWS_REGION", "us-east-1")
	githubOwner = getenv("GITHUB_OWNER", "danielcristho")
	githubRepo  = getenv("GITHUB_REPO", "lambda-microvms")
)

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func NewGithubRunnerMicrovmsStack(scope constructs.Construct, id string, props *awscdk.StackProps) awscdk.Stack {
	stack := awscdk.NewStack(scope, &id, props)

	// The deploy generates webhookSecret
	secret := awssecretsmanager.NewSecret(stack, jsii.String("GithubSecret"), &awssecretsmanager.SecretProps{
		GenerateSecretString: &awssecretsmanager.SecretStringGenerator{
			SecretStringTemplate: jsii.String(`{"token":""}`),
			GenerateStringKey:    jsii.String("webhookSecret"),
			ExcludePunctuation:   jsii.Bool(true),
		},
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	code := awss3assets.NewAsset(stack, jsii.String("RunnerCode"), &awss3assets.AssetProps{
		Path: jsii.String("build/runner"),
	})
	logGroup := newLogGroup(stack, "RunnerLogs", jsii.String("/aws/lambda-microvms/"+imageName))
	writeLogs := awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("logs:CreateLogStream", "logs:PutLogEvents"),
		Resources: &[]*string{logGroup.LogGroupArn()},
	})
	buildRole := newMicrovmRole(stack, "RunnerBuildRole", writeLogs,
		awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings("s3:GetObject"),
			Resources: &[]*string{code.Bucket().ArnForObjects(code.S3ObjectKey())},
		}))
	executionRole := newMicrovmRole(stack, "RunnerExecutionRole", writeLogs)

	image := awslambda.NewCfnMicrovmImage(stack, jsii.String("RunnerImage"), &awslambda.CfnMicrovmImageProps{
		Name:             jsii.String(imageName),
		Description:      jsii.String("Ephemeral GitHub Actions runner"),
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
				ReadyTimeoutInSeconds:    jsii.Number(60),
				Validate:                 jsii.String("ENABLED"),
				ValidateTimeoutInSeconds: jsii.Number(600),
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

	jitSecrets := stack.FormatArn(&awscdk.ArnComponents{
		Service: jsii.String("secretsmanager"), Resource: jsii.String("secret"),
		ResourceName: jsii.String(jitPrefix + "*"), ArnFormat: awscdk.ArnFormat_COLON_RESOURCE_NAME,
	})
	executionRole.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("secretsmanager:GetSecretValue", "secretsmanager:DeleteSecret"),
		Resources: &[]*string{jitSecrets},
	}))
	executionRole.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("lambda:TerminateMicrovm"),
		Resources: &[]*string{image.AttrImageArn()},
	}))

	webhook := awslambda.NewFunction(stack, jsii.String("Webhook"), &awslambda.FunctionProps{
		Runtime:      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture: awslambda.Architecture_ARM_64(),
		Handler:      jsii.String("bootstrap"),
		Code:         awslambda.Code_FromAsset(jsii.String("build/webhook"), nil),
		MemorySize:   jsii.Number(256),
		Timeout:      awscdk.Duration_Seconds(jsii.Number(10)), // GitHub gives up after 10 s
		LogGroup:     newLogGroup(stack, "WebhookLogs", nil),
		Environment: &map[string]*string{
			"SECRET_ARN":         secret.SecretArn(),
			"IMAGE_ARN":          image.AttrImageArn(),
			"EXECUTION_ROLE_ARN": executionRole.RoleArn(),
			"LOG_GROUP":          logGroup.LogGroupName(),
			"JIT_PREFIX":         jsii.String(jitPrefix),
		},
	})

	url := webhook.AddFunctionUrl(&awslambda.FunctionUrlOptions{AuthType: awslambda.FunctionUrlAuthType_NONE})
	secret.GrantRead(webhook, nil)
	executionRole.GrantPassRole(webhook.Role())
	allow := func(resource *string, actions ...string) {
		webhook.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
			Actions:   jsii.Strings(actions...),
			Resources: &[]*string{resource},
		}))
	}
	allow(image.AttrImageArn(), "lambda:RunMicrovm")
	allow(jitSecrets, "secretsmanager:CreateSecret", "secretsmanager:DeleteSecret")
	allow(jsii.String("*"), "lambda:PassNetworkConnector")

	// Managed runner to compare with the DIY one: CodeBuild gives each job its own Lambda MicroVM.
	cb := awscodebuild.NewProject(stack, jsii.String("CodebuildRunner"), &awscodebuild.ProjectProps{
		ProjectName: jsii.String(codebuildProject),
		Source: awscodebuild.Source_GitHub(&awscodebuild.GitHubSourceProps{
			Owner:   jsii.String(githubOwner),
			Repo:    jsii.String(githubRepo),
			Webhook: jsii.Bool(true),
			WebhookFilters: &[]awscodebuild.FilterGroup{
				awscodebuild.FilterGroup_InEventOf(awscodebuild.EventAction_WORKFLOW_JOB_QUEUED),
			},
		}),
		Environment: &awscodebuild.BuildEnvironment{
			BuildImage: awscodebuild.LinuxArmBuildImage_FromCodeBuildImageId(jsii.String("aws/codebuild/amazonlinux-aarch64-lambda-microvm-standard:go1.26")),
		},
		Logging: &awscodebuild.LoggingOptions{
			CloudWatch: &awscodebuild.CloudWatchLoggingOptions{LogGroup: newLogGroup(stack, "CodebuildLogs", nil)},
		},
	})
	cfn := cb.Node().DefaultChild().(awscodebuild.CfnProject)
	cfn.AddPropertyOverride(jsii.String("Environment.Type"), "ARM_LAMBDA_MICROVM")
	cfn.AddPropertyOverride(jsii.String("Environment.ComputeType"), "BUILD_MICROVM_BASE_2GB")

	for name, value := range map[string]*string{
		"WebhookUrl": url.Url(),
		"SecretArn":  secret.SecretArn(),
		"ImageArn":   image.AttrImageArn(),
		"LogGroup":   logGroup.LogGroupName(),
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
	NewGithubRunnerMicrovmsStack(app, "GithubRunnerMicrovmsStack", &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(os.Getenv("CDK_DEFAULT_ACCOUNT")),
			Region:  jsii.String(region),
		},
	})
	app.Synth(nil)
}
