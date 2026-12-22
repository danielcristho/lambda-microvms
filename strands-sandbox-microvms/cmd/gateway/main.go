// Gateway in front of the agent MicroVMs.

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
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

const (
	cookieName = "mvm"  // agent MicroVM id
	authCookie = "auth" // set after sign in
	loginPath  = "/gateway/login"
)

// Function URLs rename WWW-Authenticate, so the gateway serves a login form.
const loginPage = `<!doctype html><title>Sign in</title>
<form method="post" action="` + loginPath + `" style="font-family:monospace;margin:20vh auto;width:16em">
<p>Strands agent</p><input type="password" name="password" autofocus style="width:100%">
<p><button>Sign in</button> {msg}</p></form>`

type session struct {
	endpoint string
	token    string
	expires  time.Time
}

var (
	client   *lambdamicrovms.Client
	password string
	sessions sync.Map // microvm id -> session
	upstream = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// Headers that never go upstream.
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
	id, auth, cookies := splitCookies(req.Cookies)
	if req.RawPath == loginPath && req.RequestContext.HTTP.Method == http.MethodPost {
		return login(req), nil
	}
	if !authorized(auth) {
		return page(http.StatusUnauthorized, ""), nil
	}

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

// authToken is the cookie value, an HMAC of the password.
func authToken() string {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte("strands-gateway"))
	return hex.EncodeToString(mac.Sum(nil))
}

func authorized(cookie string) bool {
	return cookie != "" && subtle.ConstantTimeCompare([]byte(cookie), []byte(authToken())) == 1
}

// login checks the form password and sets the auth cookie.
func login(req events.LambdaFunctionURLRequest) *events.LambdaFunctionURLStreamingResponse {
	body := req.Body
	if req.IsBase64Encoded {
		raw, _ := base64.StdEncoding.DecodeString(body)
		body = string(raw)
	}
	form, _ := url.ParseQuery(body)
	if subtle.ConstantTimeCompare([]byte(form.Get("password")), []byte(password)) != 1 {
		return page(http.StatusUnauthorized, "wrong password")
	}
	return &events.LambdaFunctionURLStreamingResponse{
		StatusCode: http.StatusSeeOther,
		Headers:    map[string]string{"Location": "/"},
		Cookies:    []string{fmt.Sprintf("%s=%s; Path=/; Max-Age=43200; Secure; HttpOnly; SameSite=Lax", authCookie, authToken())},
	}
}

func page(status int, msg string) *events.LambdaFunctionURLStreamingResponse {
	return &events.LambdaFunctionURLStreamingResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "text/html; charset=utf-8"},
		Body:       strings.NewReader(strings.Replace(loginPage, "{msg}", msg, 1)),
	}
}

// splitCookies keeps the gateway cookies and passes the rest to Gradio.
func splitCookies(all []string) (id, auth string, rest []string) {
	for _, c := range all {
		if v, ok := strings.CutPrefix(c, cookieName+"="); ok {
			id = v
		} else if v, ok := strings.CutPrefix(c, authCookie+"="); ok {
			auth = v
		} else {
			rest = append(rest, c)
		}
	}
	return id, auth, rest
}

// lookup returns the endpoint and token of a live MicroVM.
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

// start runs an agent MicroVM and waits for RUNNING.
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

	// Add the MicroVM auth token.
	up.Header.Set("X-aws-proxy-auth", s.token)
	up.Header.Set("X-Forwarded-Host", req.Headers["host"])
	up.Header.Set("X-Forwarded-Proto", "https")
	return upstream.Do(up)
}
