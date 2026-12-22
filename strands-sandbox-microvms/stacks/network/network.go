// Package network builds the sandbox network with no egress.
package network

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsec2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

type Stack struct {
	awscdk.Stack
	ConnectorArn *string
}

func New(scope constructs.Construct, id string, props *awscdk.StackProps) *Stack {
	stack := awscdk.NewStack(scope, &id, props)

	// Isolated subnets only
	vpc := awsec2.NewVpc(stack, jsii.String("Vpc"), &awsec2.VpcProps{
		MaxAzs:      jsii.Number(2),
		NatGateways: jsii.Number(0),
		SubnetConfiguration: &[]*awsec2.SubnetConfiguration{{
			Name:       jsii.String("sandbox"),
			SubnetType: awsec2.SubnetType_PRIVATE_ISOLATED,
		}},
	})
	// No outbound rules, not even inside the VPC.
	sg := awsec2.NewSecurityGroup(stack, jsii.String("SandboxSg"), &awsec2.SecurityGroupProps{
		Vpc:              vpc,
		AllowAllOutbound: jsii.Bool(false),
		Description:      jsii.String("Lambda MicroVM sandbox, no egress"),
	})
	operatorRole := awsiam.NewRole(stack, jsii.String("OperatorRole"), &awsiam.RoleProps{
		AssumedBy: awsiam.NewServicePrincipal(jsii.String("lambda.amazonaws.com"), nil),
		ManagedPolicies: &[]awsiam.IManagedPolicy{
			awsiam.ManagedPolicy_FromAwsManagedPolicyName(jsii.String("AWSLambdaNetworkConnectorOperatorPolicy")),
		},
	})

	subnets := []*string{}
	for _, s := range *vpc.IsolatedSubnets() {
		subnets = append(subnets, s.SubnetId())
	}
	connector := awslambda.NewCfnNetworkConnector(stack, jsii.String("NoEgress"), &awslambda.CfnNetworkConnectorProps{
		Name:         jsii.String("strands-sandbox-no-egress"),
		OperatorRole: operatorRole.RoleArn(),
		Configuration: &awslambda.CfnNetworkConnector_ConfigProperty{
			VpcEgressConfiguration: &awslambda.CfnNetworkConnector_VpcEgressConfigurationProperty{
				AssociatedComputeResourceTypes: jsii.Strings("MicroVm"),
				SubnetIds:                      &subnets,
				SecurityGroupIds:               &[]*string{sg.SecurityGroupId()},
				NetworkProtocol:                jsii.String("IPv4"),
			},
		},
	})

	return &Stack{Stack: stack, ConnectorArn: connector.AttrArn()}
}
