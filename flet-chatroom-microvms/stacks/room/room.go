// Package room builds the chat room image, one MicroVM per group.
package room

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"

	"flet-chatroom-microvms/stacks/microvm"
)

type Props struct {
	awscdk.StackProps
	Bucket     awss3.Bucket
	UserPoolId *string
	ClientId   *string
}

type Stack struct {
	awscdk.Stack
	Image *microvm.Image
}

func New(scope constructs.Construct, id string, props *Props) *Stack {
	stack := awscdk.NewStack(scope, &id, &props.StackProps)
	image := microvm.NewImage(stack, microvm.ImageProps{
		Name:        "chat-room",
		Description: "WebSocket chat room, one MicroVM per group",
		Dir:         "images/chat",
		MemoryMiB:   2048,
		Env: map[string]*string{
			"BUCKET":        props.Bucket.BucketName(),
			"BUCKET_REGION": stack.Region(),
			"USER_POOL_ID":  props.UserPoolId,
			"CLIENT_ID":     props.ClientId,
		},
	})
	// Generate presigned url for upload and download.
	props.Bucket.GrantPut(image.ExecutionRole, jsii.String("uploads/*"))
	props.Bucket.GrantRead(image.ExecutionRole, jsii.String("uploads/*"))

	out := func(name string, value *string) {
		awscdk.NewCfnOutput(stack, jsii.String(name), &awscdk.CfnOutputProps{Value: value})
	}
	out("ImageArn", image.Image.AttrImageArn())
	out("ExecutionRoleArn", image.ExecutionRole.RoleArn())
	out("LogGroup", image.LogGroup.LogGroupName())

	return &Stack{Stack: stack, Image: image}
}
