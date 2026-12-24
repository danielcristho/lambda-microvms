// Package web hosts the static Flet frontend on AWS Amplify.
package web

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsamplify"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

func New(scope constructs.Construct, id string, props *awscdk.StackProps) awscdk.Stack {
	stack := awscdk.NewStack(scope, &id, props)

	app := awsamplify.NewCfnApp(stack, jsii.String("App"), &awsamplify.CfnAppProps{
		Name:     jsii.String("flet-chatroom-microvms"),
		Platform: jsii.String("WEB"),
		CustomRules: []interface{}{

			&awsamplify.CfnApp_CustomRuleProperty{

				Source: jsii.String("/<*>"),
				Target: jsii.String("/index.html"),
				Status: jsii.String("404-200"),
			},
		},
	})

	branch := awsamplify.NewCfnBranch(stack, jsii.String("Main"), &awsamplify.CfnBranchProps{
		AppId:           app.AttrAppId(),
		BranchName:      jsii.String("main"),
		Stage:           jsii.String("PRODUCTION"),
		EnableAutoBuild: jsii.Bool(false),
	})

	awscdk.NewCfnOutput(stack, jsii.String("AppId"), &awscdk.CfnOutputProps{Value: app.AttrAppId()})
	awscdk.NewCfnOutput(stack, jsii.String("Url"), &awscdk.CfnOutputProps{
		Value: jsii.String(fmt.Sprintf("https://%s.%s", *branch.BranchName(), *app.AttrDefaultDomain())),
	})
	return stack
}
