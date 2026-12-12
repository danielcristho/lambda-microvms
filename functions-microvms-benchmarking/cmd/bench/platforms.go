package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"functions-microvms-benchmarking/workload"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms/types"
)

type function struct {
	client *lambda.Client
	name   string
}

func (f *function) call(ctx context.Context, req workload.Request) (workload.Response, error) {
	res, _, err := f.callWithInit(ctx, req)
	return res, err
}

func (f *function) callWithInit(ctx context.Context, req workload.Request) (workload.Response, float64, error) {
	var res workload.Response
	payload, err := json.Marshal(req)
	if err != nil {
		return res, 0, err
	}
	out, err := f.client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName: &f.name,
		Payload:      payload,
		LogType:      lambdatypes.LogTypeTail,
	})
	if err != nil {
		return res, 0, err
	}
	if out.FunctionError != nil {
		return res, 0, fmt.Errorf("function error: %s", out.Payload)
	}
	logs, _ := base64.StdEncoding.DecodeString(aws.ToString(out.LogResult))
	err = json.Unmarshal(out.Payload, &res)
	return res, parseInitMs(string(logs)), err
}

func (f *function) renew(ctx context.Context) error {
	_, err := f.client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: &f.name,
		Environment:  &lambdatypes.Environment{Variables: map[string]string{"BENCH_NONCE": rand.Text()}},
	})
	if err != nil {
		return err
	}
	return lambda.NewFunctionUpdatedV2Waiter(f.client).Wait(ctx, &lambda.GetFunctionInput{FunctionName: &f.name}, 2*time.Minute)
}

var initDuration = regexp.MustCompile(`Init Duration: ([\d.]+) ms`)

func parseInitMs(logs string) float64 {
	m := initDuration.FindStringSubmatch(logs)
	if m == nil {
		return 0
	}
	ms, _ := strconv.ParseFloat(m[1], 64)
	return ms
}

type microvms struct {
	client   *lambdamicrovms.Client
	http     *http.Client
	imageArn string
	roleArn  string
	logGroup string
}

type vm struct {
	*microvms
	id    string
	url   string
	token string
}

func (m *microvms) launch(ctx context.Context, maxLife time.Duration, suspendable bool) (*vm, error) {
	in := &lambdamicrovms.RunMicrovmInput{
		ImageIdentifier:          &m.imageArn,
		ExecutionRoleArn:         &m.roleArn,
		MaximumDurationInSeconds: aws.Int32(int32(maxLife.Seconds())),
		Logging:                  &types.LoggingMemberCloudWatch{Value: types.CloudWatchLogging{LogGroup: &m.logGroup}},
	}
	if suspendable {
		in.IdlePolicy = &types.IdlePolicy{
			AutoResumeEnabled:        aws.Bool(true),
			MaxIdleDurationSeconds:   aws.Int32(900),
			SuspendedDurationSeconds: in.MaximumDurationInSeconds,
		}
	}
	out, err := m.client.RunMicrovm(ctx, in)
	if err != nil {
		return nil, err
	}
	host := strings.TrimPrefix(aws.ToString(out.Endpoint), "https://")
	return &vm{microvms: m, id: aws.ToString(out.MicrovmId), url: "https://" + host}, nil
}

func (v *vm) authorize(ctx context.Context) error {
	out, err := v.client.CreateMicrovmAuthToken(ctx, &lambdamicrovms.CreateMicrovmAuthTokenInput{
		MicrovmIdentifier:   &v.id,
		ExpirationInMinutes: aws.Int32(60),
		AllowedPorts:        []types.PortSpecification{&types.PortSpecificationMemberPort{Value: 8080}},
	})
	if err != nil {
		return err
	}
	v.token = out.AuthToken["X-aws-proxy-auth"]
	if v.token == "" {
		return errors.New("auth token missing from response")
	}
	return nil
}

func (v *vm) call(ctx context.Context, r workload.Request) (workload.Response, error) {
	var res workload.Response
	body, err := json.Marshal(r)
	if err != nil {
		return res, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.url+"/work", bytes.NewReader(body))
	if err != nil {
		return res, err
	}
	req.Header.Set("X-aws-proxy-auth", v.token)
	resp, err := v.http.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return res, err
	}
	if resp.StatusCode != http.StatusOK {
		return res, httpError{resp.StatusCode, fmt.Sprintf("HTTP %d: %.200s", resp.StatusCode, data)}
	}
	err = json.Unmarshal(data, &res)
	return res, err
}

func (v *vm) callUntilReady(ctx context.Context, req workload.Request) (workload.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		res, err := v.call(ctx, req)
		if err == nil {
			return res, nil
		}
		// A 4xx other than 429 comes from our app, so retrying won't help.
		var he httpError
		if errors.As(err, &he) && he.code >= 400 && he.code < 500 && he.code != http.StatusTooManyRequests {
			return res, err
		}
		if sleep(ctx, 50*time.Millisecond) != nil {
			return res, fmt.Errorf("not ready: %w", err)
		}
	}
}

type httpError struct {
	code int
	msg  string
}

func (e httpError) Error() string { return e.msg }

func (v *vm) suspend(ctx context.Context) error {
	_, err := v.client.SuspendMicrovm(ctx, &lambdamicrovms.SuspendMicrovmInput{MicrovmIdentifier: &v.id})
	return err
}

func (v *vm) state(ctx context.Context) (types.MicrovmState, error) {
	out, err := v.client.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: &v.id})
	if err != nil {
		return "", err
	}
	return out.State, nil
}

func (v *vm) terminate(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if _, err := v.client.TerminateMicrovm(ctx, &lambdamicrovms.TerminateMicrovmInput{MicrovmIdentifier: &v.id}); err != nil {
		log.Printf("WARNING: could not terminate %s, it stops by itself at its maximum duration: %v", v.id, err)
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
