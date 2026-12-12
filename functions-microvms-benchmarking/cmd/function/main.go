package main

import (
	"context"
	"log"

	"functions-microvms-benchmarking/workload"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(workload.New(dynamodb.NewFromConfig(cfg)).Do)
}
