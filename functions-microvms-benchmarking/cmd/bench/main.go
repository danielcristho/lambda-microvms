// Command bench compares Lambda Functions with Lambda MicroVMs.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"functions-microvms-benchmarking/workload"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	region    = "us-east-1"
	stackName = "FunctionsMicrovmsBenchmarkingStack"

	ratePerSecond = 8
	vmLife        = 15 * time.Minute
)

var (
	light  = workload.Request{Iterations: 1_000}
	medium = workload.Request{Iterations: 200_000}
	heavy  = workload.Request{Iterations: 5_000_000}
)

type outputs struct {
	BucketName, TableName, ProductTable, FunctionName, ImageArn, ExecutionRoleArn, MicrovmLogGroup string
}

type options struct {
	launches, requests, reps int
	gaps                     []time.Duration
}

type bench struct {
	options
	fn     *function
	vms    *microvms
	rec    *recorder
	withDB workload.Request // light, plus reading and updating a product in DynamoDB
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	tests := flag.String("tests", "cold,warm,concurrency,db,reuse", "tests to run")
	gaps := flag.String("gaps", "1m,5m,15m,30m,60m", "idle gaps for the reuse test")
	outputsFile := flag.String("outputs", "outputs.json", "stack outputs from just deploy")
	var o options
	flag.IntVar(&o.launches, "launches", 50, "cold starts per platform")
	flag.IntVar(&o.requests, "requests", 500, "requests per platform for warm and for each concurrency level")
	flag.IntVar(&o.reps, "reps", 5, "environments per platform for each idle gap")
	flag.Parse()

	if o.launches < 1 || o.requests < 1 || o.reps < 1 {
		return errors.New("-launches, -requests and -reps must be at least 1")
	}
	var err error
	if o.gaps, err = parseGaps(*gaps); err != nil {
		return err
	}
	b := &bench{options: o}
	all := map[string]func(context.Context) error{
		"cold": b.cold, "warm": b.warm, "concurrency": b.concurrency, "db": b.db, "reuse": b.reuse,
	}
	names := strings.Split(*tests, ",")
	for _, name := range names {
		if all[name] == nil {
			return fmt.Errorf("unknown test %q", name)
		}
	}
	out, err := readOutputs(*outputsFile)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region),
		config.WithHTTPClient(awshttp.NewBuildableClient().WithTransportOptions(func(t *http.Transport) {
			t.MaxIdleConnsPerHost = 100
		})))
	if err != nil {
		return err
	}

	runID := time.Now().UTC().Format("20060102T150405Z")
	path := filepath.Join("results", runID+".jsonl")
	if err := os.MkdirAll("results", 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 100
	b.withDB = workload.Request{Iterations: light.Iterations, Table: out.ProductTable}
	b.fn = &function{lambda.NewFromConfig(cfg), out.FunctionName}
	b.vms = &microvms{
		client:   lambdamicrovms.NewFromConfig(cfg),
		http:     &http.Client{Timeout: time.Minute, Transport: transport},
		imageArn: out.ImageArn,
		roleArn:  out.ExecutionRoleArn,
		logGroup: out.MicrovmLogGroup,
	}
	b.rec = &recorder{out: file}

	var failed error
	for _, name := range names {
		log.Printf("running %s", name)
		if err := all[name](ctx); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", name, err))
		}
		if ctx.Err() != nil {
			break
		}
	}

	summaries := summarize(b.rec.trials)
	printSummary(os.Stdout, summaries)
	log.Printf("raw results: %s", path)
	if len(summaries) > 0 {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		failed = errors.Join(failed,
			upload(saveCtx, s3.NewFromConfig(cfg), out.BucketName, path),
			saveSummaries(saveCtx, dynamodb.NewFromConfig(cfg), out.TableName, runID, summaries))
	}
	return failed
}

func (b *bench) cold(ctx context.Context) error {
	for range b.launches {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b.rec.add(b.coldFunction(ctx, light))
		b.rec.add(b.coldMicrovm(ctx, light))
	}
	return nil
}

func (b *bench) coldFunction(ctx context.Context, req workload.Request) trial {
	t := trial{Platform: "function", Test: "cold"}
	if err := b.fn.renew(ctx); err != nil {
		t.set(0, workload.Response{}, err)
		return t
	}
	start := time.Now()
	res, initMs, err := b.fn.callWithInit(ctx, req)
	latency := time.Since(start)
	if err == nil && res.Count != 1 {
		err = fmt.Errorf("not a cold start: count is %d", res.Count)
	}
	t.InitMs = initMs
	t.set(latency, res, err)
	return t
}

func (b *bench) coldMicrovm(ctx context.Context, req workload.Request) trial {
	t := trial{Platform: "microvm", Test: "cold"}
	start := time.Now()
	v, err := b.vms.launch(ctx, vmLife, false)
	if err != nil {
		t.set(0, workload.Response{}, err)
		return t
	}
	defer v.terminate(ctx)
	t.APIMs = ms(time.Since(start))

	var res workload.Response
	if err = v.authorize(ctx); err == nil {
		res, err = v.callUntilReady(ctx, req)
	}
	t.set(time.Since(start), res, err)
	return t
}

// db repeats cold and warm with a DynamoDB read and update in every request,
// so the first request also pays for the connection to DynamoDB.
func (b *bench) db(ctx context.Context) error {
	for range b.launches {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, t := range []trial{b.coldFunction(ctx, b.withDB), b.coldMicrovm(ctx, b.withDB)} {
			t.Test, t.Param = "db", "cold"
			b.rec.add(t)
		}
	}

	v, _, err := b.readyVM(ctx, vmLife, false, light)
	if err != nil {
		return err
	}
	defer v.terminate(ctx)
	b.load(ctx, "function", "db", "warm", 1, b.withDB, b.fn.call)
	b.load(ctx, "microvm", "db", "warm", 1, b.withDB, v.call)
	return ctx.Err()
}

func (b *bench) readyVM(ctx context.Context, maxLife time.Duration, suspendable bool, req workload.Request) (*vm, workload.Response, error) {
	v, err := b.vms.launch(ctx, maxLife, suspendable)
	if err != nil {
		return nil, workload.Response{}, err
	}
	if err = v.authorize(ctx); err == nil {
		var res workload.Response
		if res, err = v.callUntilReady(ctx, req); err == nil {
			return v, res, nil
		}
	}
	v.terminate(ctx)
	return nil, workload.Response{}, err
}

func (b *bench) warm(ctx context.Context) error {
	v, _, err := b.readyVM(ctx, vmLife, false, light)
	if err != nil {
		return err
	}
	defer v.terminate(ctx)

	b.load(ctx, "function", "warm", "", 1, light, b.fn.call)
	b.load(ctx, "microvm", "warm", "", 1, light, v.call)
	return ctx.Err()
}

func (b *bench) concurrency(ctx context.Context) error {
	v, _, err := b.readyVM(ctx, vmLife, false, light)
	if err != nil {
		return err
	}
	defer v.terminate(ctx)

	for _, c := range []int{1, 10, 25, 50, 100} {
		param := fmt.Sprintf("c=%d", c)
		b.load(ctx, "function", "concurrency", param, c, medium, b.fn.call)
		b.load(ctx, "microvm", "concurrency", param, c, medium, v.call)
	}
	return ctx.Err()
}

type callFunc func(ctx context.Context, req workload.Request) (workload.Response, error)

func (b *bench) load(ctx context.Context, platform, test, param string, c int, req workload.Request, call callFunc) {
	paced(ctx, 2*c, c, func() { call(ctx, req) })
	paced(ctx, b.requests, c, func() {
		if ctx.Err() != nil {
			return
		}
		t := trial{Platform: platform, Test: test, Param: param}
		start := time.Now()
		res, err := call(ctx, req)
		t.set(time.Since(start), res, err)
		b.rec.add(t)
	})
}

func paced(ctx context.Context, n, c int, do func()) {
	interval := time.Duration(c) * time.Second / ratePerSecond
	for ; n > 0 && ctx.Err() == nil; n -= c {
		next := time.After(interval)
		batch(min(n, c), c, do)
		select {
		case <-next:
		case <-ctx.Done():
		}
	}
}

func batch(n, c int, do func()) {
	jobs := make(chan struct{})
	var wg sync.WaitGroup
	for range c {
		wg.Go(func() {
			for range jobs {
				do()
			}
		})
	}
	for range n {
		jobs <- struct{}{}
	}
	close(jobs)
	wg.Wait()
}

func (b *bench) reuse(ctx context.Context) error {
	for _, gap := range b.gaps {
		log.Printf("reuse: idle for %s", gap)
		var wg sync.WaitGroup
		wg.Go(func() { b.reuseFunction(ctx, gap) })
		for range b.reps {
			wg.Go(func() { b.rec.add(b.reuseMicrovm(ctx, gap)) })
		}
		wg.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

func (b *bench) reuseFunction(ctx context.Context, gap time.Duration) {
	fail := func(err error) {
		t := trial{Platform: "function", Test: "reuse", Param: gap.String()}
		t.set(0, workload.Response{}, err)
		b.rec.add(t)
	}
	if err := b.fn.renew(ctx); err != nil {
		fail(err)
		return
	}

	var mu sync.Mutex
	before := map[string]bool{}
	var firstErr error
	batch(b.reps, b.reps, func() {
		res, err := b.fn.call(ctx, heavy)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			firstErr = err
			return
		}
		before[res.InstanceID] = true
	})
	if len(before) != b.reps {
		fail(errors.Join(fmt.Errorf("wanted %d environments, got %d", b.reps, len(before)), firstErr))
		return
	}
	if err := sleep(ctx, gap); err != nil {
		fail(err)
		return
	}

	batch(b.reps, b.reps, func() {
		t := trial{Platform: "function", Test: "reuse", Param: gap.String()}
		start := time.Now()
		res, err := b.fn.call(ctx, heavy)
		t.set(time.Since(start), res, err)
		kept := before[res.InstanceID]
		t.StateKept = &kept
		b.rec.add(t)
	})
}

func (b *bench) reuseMicrovm(ctx context.Context, gap time.Duration) trial {
	t := trial{Platform: "microvm", Test: "reuse", Param: gap.String()}
	fail := func(err error) trial {
		t.set(0, workload.Response{}, err)
		return t
	}

	v, first, err := b.readyVM(ctx, gap+vmLife, true, heavy)
	if err != nil {
		return fail(err)
	}
	defer v.terminate(ctx)
	if err := v.suspend(ctx); err != nil {
		return fail(err)
	}
	if err := sleep(ctx, gap); err != nil {
		return fail(err)
	}
	if state, err := v.state(ctx); err != nil {
		return fail(err)
	} else if state != "SUSPENDED" {
		return fail(fmt.Errorf("expected SUSPENDED, got %s", state))
	}
	if err := v.authorize(ctx); err != nil {
		return fail(err)
	}

	start := time.Now()
	res, err := v.callUntilReady(ctx, heavy)
	t.set(time.Since(start), res, err)
	t.VM, t.IDBefore, t.IDAfter = v.id, first.InstanceID, res.InstanceID
	kept := res.InstanceID == first.InstanceID && res.Count > first.Count
	t.StateKept = &kept
	return t
}

func parseGaps(s string) ([]time.Duration, error) {
	var gaps []time.Duration
	for part := range strings.SplitSeq(s, ",") {
		d, err := time.ParseDuration(part)
		if err != nil {
			return nil, err
		}
		if d < 30*time.Second || d+vmLife > 8*time.Hour {
			return nil, fmt.Errorf("gap %s must be between 30s and %s", d, 8*time.Hour-vmLife)
		}
		gaps = append(gaps, d)
	}
	return gaps, nil
}

func readOutputs(path string) (outputs, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return outputs{}, fmt.Errorf("run just deploy first: %w", err)
	}
	var stacks map[string]outputs
	if err := json.Unmarshal(data, &stacks); err != nil {
		return outputs{}, err
	}
	out := stacks[stackName]
	for _, v := range []string{out.BucketName, out.TableName, out.ProductTable, out.FunctionName, out.ImageArn, out.ExecutionRoleArn, out.MicrovmLogGroup} {
		if v == "" {
			return out, fmt.Errorf("%s: missing outputs for %s", path, stackName)
		}
	}
	return out, nil
}

func upload(ctx context.Context, client *s3.Client, bucket, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	key := filepath.ToSlash(path)
	_, err = client.PutObject(ctx, &s3.PutObjectInput{Bucket: &bucket, Key: &key, Body: bytes.NewReader(data)})
	return err
}

func saveSummaries(ctx context.Context, client *dynamodb.Client, table, runID string, summaries []summary) error {
	str := func(s string) ddbtypes.AttributeValue { return &ddbtypes.AttributeValueMemberS{Value: s} }
	num := func(f float64) ddbtypes.AttributeValue {
		return &ddbtypes.AttributeValueMemberN{Value: strconv.FormatFloat(f, 'f', -1, 64)}
	}
	for _, s := range summaries {
		_, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: &table, Item: map[string]ddbtypes.AttributeValue{
			"run":          str(runID),
			"trial":        str(strings.Join([]string{s.Test, s.Param, s.Platform}, "#")),
			"n":            num(float64(s.N)),
			"errors":       num(float64(s.Errors)),
			"stateKept":    num(float64(s.Kept)),
			"p50Ms":        num(s.P50),
			"p95Ms":        num(s.P95),
			"p99Ms":        num(s.P99),
			"computeP50Ms": num(s.ComputeP50),
		}})
		if err != nil {
			return err
		}
	}
	return nil
}
