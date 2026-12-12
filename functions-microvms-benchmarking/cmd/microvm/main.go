package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"

	"functions-microvms-benchmarking/workload"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

const hookPath = "POST /aws/lambda-microvms/runtime/v1/"

func main() {
	// Runs at image build, before the snapshot. That is fine: credentials
	// are only fetched from the execution role on the first DynamoDB call.
	cfg, err := config.LoadDefaultConfig(context.Background(), config.WithDefaultRegion("us-east-1"))
	if err != nil {
		log.Fatal(err)
	}
	instance := workload.New(dynamodb.NewFromConfig(cfg))
	log.Print("server started")

	app := http.NewServeMux()
	app.HandleFunc("POST /work", func(w http.ResponseWriter, r *http.Request) {
		var req workload.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := instance.Do(r.Context(), req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	})

	hooks := http.NewServeMux()
	hooks.HandleFunc(hookPath+"ready", func(http.ResponseWriter, *http.Request) {})
	hooks.HandleFunc(hookPath+"validate", func(_ http.ResponseWriter, r *http.Request) {
		instance.Do(r.Context(), workload.Request{Iterations: 1000})
	})
	hooks.HandleFunc(hookPath+"run", func(http.ResponseWriter, *http.Request) {
		log.Printf("run hook: new id %s", instance.Reset())
	})

	go func() { log.Fatal(http.ListenAndServe(":9000", hooks)) }()
	log.Fatal(http.ListenAndServe(":8080", app))
}
