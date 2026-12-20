// Command gateway sits between the browser and the agent MicroVM.
//
// Browsers can't send X-aws-proxy-auth, so the gateway checks a password,
// starts one agent MicroVM per browser session, and forwards every request
// with a token, streaming the response back (Gradio uses server-sent events).
package main

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

const cookieName = "mvm"

type session struct {
	endpoint string
	token    string
	expires  time.Time
}

var (
	client   *lambdamicrovms.Client
	password string
	// ponytail: per-instance cache, a cold instance pays one GetMicrovm + token per session
	sessions sync.Map // microvm id -> session
	upstream = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// Hop-by-hop headers, and the gateway's own password, never go upstream.
var dropRequest = map[string]bool{"host": true, "authorization": true, "connection": true, "content-length": true, "cookie": true}
var dropResponse = map[string]bool{"connection": true, "transfer-encoding": true, "content-length": true, "set-cookie": true}

func main() {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal(err)
	}
	client = lambdamicrovms.NewFromConfig(cfg)
	secret, err := secretsmanager.NewFromConfig(cfg).GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(os.Getenv("PASSWORD_SECRET_ARN")),
	})
	if err != nil {
		log.Fatal(err)
	}
	password = aws.ToString(secret.SecretString)
	lambda.Start(handle)
}

func handle(ctx context.Context, req events.LambdaFunctionURLRequest) (*events.LambdaFunctionURLStreamingResponse, error) {
	// Checked before anything else, so a stranger with the URL can't start a MicroVM.
	if !authorized(req.Headers["authorization"]) {
		return &events.LambdaFunctionURLStreamingResponse{
			StatusCode: http.StatusUnauthorized,
			Headers:    map[string]string{"WWW-Authenticate": `Basic realm="strands-agent"`},
			Body:       strings.NewReader("password required\n"),
		}, nil
	}

	id, cookies := splitCookies(req.Cookies)
	var setCookies []string
	s, err := lookup(ctx, id)
	if err != nil {
		if id, err = start(ctx); err != nil {
			return nil, err
		}
		if s, err = lookup(ctx, id); err != nil {
			return nil, err
		}
		setCookies = append(setCookies, fmt.Sprintf("%s=%s; Path=/; Secure; HttpOnly; SameSite=Lax", cookieName, id))
	}

	resp, err := forward(ctx, req, s, cookies)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	for k, v := range resp.Header {
		if !dropResponse[strings.ToLower(k)] {
			headers[k] = strings.Join(v, ", ")
		}
	}
	return &events.LambdaFunctionURLStreamingResponse{
		StatusCode: resp.StatusCode,
		Headers:    headers,
		Body:       resp.Body,
		Cookies:    append(setCookies, resp.Header.Values("Set-Cookie")...),
	}, nil
}

func authorized(header string) bool {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(header, "Basic "))
	if err != nil {
		return false
	}
	_, pass, _ := strings.Cut(string(raw), ":") // any user name
	return subtle.ConstantTimeCompare([]byte(pass), []byte(password)) == 1
}

// splitCookies takes the gateway's session cookie out and keeps the rest for Gradio.
func splitCookies(all []string) (id string, rest []string) {
	for _, c := range all {
		if v, ok := strings.CutPrefix(c, cookieName+"="); ok {
			id = v
		} else {
			rest = append(rest, c)
		}
	}
	return id, rest
}

// lookup returns a usable endpoint and token for a live MicroVM, or an error if there is none.
func lookup(ctx context.Context, id string) (session, error) {
	if id == "" {
		return session{}, errors.New("no session")
	}
	if v, ok := sessions.Load(id); ok && time.Now().Before(v.(session).expires) {
		return v.(session), nil
	}
	vm, err := client.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: &id})
	if err != nil {
		return session{}, err
	}
	if vm.State == types.MicrovmStateTerminating || vm.State == types.MicrovmStateTerminated {
		return session{}, fmt.Errorf("%s is %s", id, vm.State)
	}
	tok, err := client.CreateMicrovmAuthToken(ctx, &lambdamicrovms.CreateMicrovmAuthTokenInput{
		MicrovmIdentifier:   &id,
		ExpirationInMinutes: aws.Int32(60),
		AllowedPorts:        []types.PortSpecification{&types.PortSpecificationMemberPort{Value: 8080}},
	})
	if err != nil {
		return session{}, err
	}
	s := session{
		endpoint: "https://" + strings.TrimPrefix(aws.ToString(vm.Endpoint), "https://"),
		token:    tok.AuthToken["X-aws-proxy-auth"],
		expires:  time.Now().Add(55 * time.Minute),
	}
	sessions.Store(id, s)
	return s, nil
}

// start runs a new agent MicroVM and waits until it serves traffic.
func start(ctx context.Context) (string, error) {
	t0 := time.Now()
	out, err := client.RunMicrovm(ctx, &lambdamicrovms.RunMicrovmInput{
		ImageIdentifier:          aws.String(os.Getenv("AGENT_IMAGE_ARN")),
		ExecutionRoleArn:         aws.String(os.Getenv("AGENT_ROLE_ARN")),
		MaximumDurationInSeconds: aws.Int32(3600),
		IdlePolicy: &types.IdlePolicy{
			MaxIdleDurationSeconds:   aws.Int32(300),
			SuspendedDurationSeconds: aws.Int32(3600),
			AutoResumeEnabled:        aws.Bool(true),
		},
		Logging: &types.LoggingMemberCloudWatch{Value: types.CloudWatchLogging{LogGroup: aws.String(os.Getenv("AGENT_LOG_GROUP"))}},
	})
	if err != nil {
		return "", err
	}
	id := aws.ToString(out.MicrovmId)
	for state := out.State; state != types.MicrovmStateRunning; {
		if time.Since(t0) > 60*time.Second {
			return "", fmt.Errorf("%s still %s after 60s", id, state)
		}
		time.Sleep(500 * time.Millisecond)
		vm, err := client.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: &id})
		if err != nil {
			return "", err
		}
		state = vm.State
	}
	log.Printf("started %s in %s", id, time.Since(t0).Round(time.Millisecond))
	return id, nil
}

func forward(ctx context.Context, req events.LambdaFunctionURLRequest, s session, cookies []string) (*http.Response, error) {
	var body io.Reader = strings.NewReader(req.Body)
	if req.IsBase64Encoded {
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	target := s.endpoint + req.RawPath
	if req.RawQueryString != "" {
		target += "?" + req.RawQueryString
	}
	up, err := http.NewRequestWithContext(ctx, req.RequestContext.HTTP.Method, target, body)
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		if !dropRequest[strings.ToLower(k)] {
			up.Header.Set(k, v)
		}
	}
	if len(cookies) > 0 {
		up.Header.Set("Cookie", strings.Join(cookies, "; "))
	}
	up.Header.Set("X-aws-proxy-auth", s.token)
	up.Header.Set("X-Forwarded-Host", req.Headers["host"])
	up.Header.Set("X-Forwarded-Proto", "https")
	return upstream.Do(up)
}
