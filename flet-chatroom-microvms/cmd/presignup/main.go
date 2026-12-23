// Command presignup confirms new Cognito users so they can sign in right away.
package main

import (
	"context"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
)

func handler(_ context.Context, e events.CognitoEventUserPoolsPreSignup) (events.CognitoEventUserPoolsPreSignup, error) {
	e.Response.AutoConfirmUser = true
	return e, nil
}

func main() {
	lambda.Start(handler)
}
