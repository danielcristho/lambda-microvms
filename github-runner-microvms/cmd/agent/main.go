// Command agent serves the MicroVM hooks: it starts the GitHub runner on /run and
// terminates its own MicroVM once the single job is done.
package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

const (
	hookPath  = "POST /aws/lambda-microvms/runtime/v1/"
	runnerDir = "/runner"
)

func main() {
	var once sync.Once
	hooks := http.NewServeMux()
	hooks.HandleFunc(hookPath+"ready", func(http.ResponseWriter, *http.Request) {})
	hooks.HandleFunc(hookPath+"validate", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() { log.Printf("validate took %s", time.Since(start)) }()
		for _, c := range [][]string{
			{runnerDir + "/bin/Runner.Listener", "--version"},
			{"go", "version"},
			// Read go cache.
			{"sh", "-c", "find /root/.cache/go-build /root/go/pkg/mod -type f -exec cat {} + > /dev/null"},
		} {
			if out, err := exec.CommandContext(r.Context(), c[0], c[1:]...).CombinedOutput(); err != nil {
				log.Printf("validate %s: %v: %s", c[0], err, out)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
	})
	hooks.HandleFunc(hookPath+"run", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var run struct {
			MicrovmID string `json:"microvmId"`
			Payload   string `json:"runHookPayload"`
		}
		var keys map[string]any
		json.Unmarshal(body, &run)
		json.Unmarshal(body, &keys)
		log.Printf("run hook: id %s, body keys %v", run.MicrovmID, slices.Sorted(maps.Keys(keys)))
		if run.MicrovmID == "" || run.Payload == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		once.Do(func() { go job(run.MicrovmID, run.Payload) })
	})
	log.Print("agent started")
	log.Fatal(http.ListenAndServe(":9000", hooks))
}

// job reads the JIT config from secretsmanager, runs the GitHub runner, and terminates the MicroVM.
func job(id, secretName string) {
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithDefaultRegion("us-east-1"))
	if err != nil {
		log.Printf("aws config: %v", err)
		return
	}
	if jit, err := takeSecret(ctx, secretsmanager.NewFromConfig(cfg), secretName); err != nil {
		log.Printf("jit config: %v", err)
	} else {
		cmd := exec.Command(runnerDir+"/run.sh", "--jitconfig", jit)
		cmd.Dir, cmd.Stdout, cmd.Stderr = runnerDir, os.Stdout, os.Stderr
		log.Printf("runner exited: %v", cmd.Run())
	}
	_, err = lambdamicrovms.NewFromConfig(cfg).TerminateMicrovm(ctx, &lambdamicrovms.TerminateMicrovmInput{MicrovmIdentifier: &id})
	log.Printf("terminate %s: %v", id, err)
}

func takeSecret(ctx context.Context, sm *secretsmanager.Client, name string) (string, error) {
	out, err := sm.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &name})
	if err != nil {
		return "", err
	}
	if _, err := sm.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: &name, ForceDeleteWithoutRecovery: aws.Bool(true)}); err != nil {
		log.Printf("delete %s: %v", name, err)
	}
	return aws.ToString(out.SecretString), nil
}
