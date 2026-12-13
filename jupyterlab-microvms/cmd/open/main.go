// Command open runs a MicroVM and proxies its JupyterLab to localhost with the auth header.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms/types"
)

func main() {
	id := flag.String("microvm", "", "existing MicroVM ID; empty runs a new one")
	imageArn := flag.String("image", "", "MicroVM image ARN")
	roleArn := flag.String("role", "", "execution role ARN")
	logGroup := flag.String("log-group", "", "CloudWatch log group")
	idle := flag.Int("idle", 300, "seconds without inbound traffic before suspend")
	addr := flag.String("addr", "localhost:8888", "local listen address")
	flag.Parse()

	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("us-east-1"))
	if err != nil {
		log.Fatal(err)
	}
	client := lambdamicrovms.NewFromConfig(cfg)

	var endpoint string
	if *id == "" {
		out, err := client.RunMicrovm(ctx, &lambdamicrovms.RunMicrovmInput{
			ImageIdentifier:          imageArn,
			ExecutionRoleArn:         roleArn,
			MaximumDurationInSeconds: aws.Int32(8 * 3600),
			IdlePolicy: &types.IdlePolicy{
				MaxIdleDurationSeconds:   aws.Int32(int32(*idle)),
				SuspendedDurationSeconds: aws.Int32(8 * 3600),
				AutoResumeEnabled:        aws.Bool(true),
			},
			Logging: &types.LoggingMemberCloudWatch{Value: types.CloudWatchLogging{LogGroup: logGroup}},
		})
		if err != nil {
			log.Fatal(err)
		}
		*id, endpoint = aws.ToString(out.MicrovmId), aws.ToString(out.Endpoint)
		log.Printf("started %s (stop it with: just terminate %s)", *id, *id)
	} else {
		out, err := client.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: id})
		if err != nil {
			log.Fatal(err)
		}
		endpoint = aws.ToString(out.Endpoint)
		log.Printf("reusing %s, state %s", *id, out.State)
	}
	target := &url.URL{Scheme: "https", Host: strings.TrimPrefix(endpoint, "https://")}

	var token atomic.Value
	refresh := func() error {
		out, err := client.CreateMicrovmAuthToken(ctx, &lambdamicrovms.CreateMicrovmAuthTokenInput{
			MicrovmIdentifier:   id,
			ExpirationInMinutes: aws.Int32(60),
			AllowedPorts:        []types.PortSpecification{&types.PortSpecificationMemberPort{Value: 8080}},
		})
		if err != nil {
			return err
		}
		token.Store(out.AuthToken["X-aws-proxy-auth"])
		return nil
	}
	if err := refresh(); err != nil {
		log.Fatal(err)
	}
	go func() {
		for range time.Tick(50 * time.Minute) {
			if err := refresh(); err != nil {
				log.Printf("token refresh: %v", err)
			}
		}
	}()

	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = target.Host
		r.Out.Header.Set("X-aws-proxy-auth", token.Load().(string))
	}}
	log.Printf("JupyterLab: http://%s/lab/tree/qwen.ipynb", *addr)
	log.Fatal(http.ListenAndServe(*addr, proxy))
}
