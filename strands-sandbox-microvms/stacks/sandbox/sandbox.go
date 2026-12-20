// Package sandbox builds the MicroVM image that runs the agent's code.
package sandbox

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/constructs-go/constructs/v10"

	"strands-sandbox-microvms/stacks/microvm"
)

type Stack struct {
	awscdk.Stack
	Image *microvm.Image
}

func New(scope constructs.Construct, id string, props *awscdk.StackProps) *Stack {
	stack := awscdk.NewStack(scope, &id, props)
	image := microvm.NewImage(stack, microvm.ImageProps{
		Name:        "strands-sandbox",
		Description: "Python sandbox for a Strands agent, with pandas loaded before the snapshot",
		Dir:         "images/sandbox",
		MemoryMiB:   2048,
	})
	return &Stack{Stack: stack, Image: image}
}
