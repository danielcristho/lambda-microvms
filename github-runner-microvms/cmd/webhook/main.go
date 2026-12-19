// Command webhook receives GitHub workflow_job events and starts one MicroVM runner per queued job.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

const label = "microvm"

type secret struct {
	Token         string `json:"token"`
	WebhookSecret string `json:"webhookSecret"`
}

type jobEvent struct {
	Action      string `json:"action"`
	WorkflowJob struct {
		ID     int64    `json:"id"`
		Labels []string `json:"labels"`
	} `json:"workflow_job"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

type handler struct {
	secrets  *secretsmanager.Client
	microvms *lambdamicrovms.Client
}

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	h := handler{secretsmanager.NewFromConfig(cfg), lambdamicrovms.NewFromConfig(cfg)}
	lambda.Start(h.handle)
}

func (h handler) handle(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		var err error
		if body, err = base64.StdEncoding.DecodeString(req.Body); err != nil {
			return reply(http.StatusBadRequest), nil
		}
	}
	s, err := h.secret(ctx)
	if err != nil {
		return reply(http.StatusInternalServerError), err
	}
	if !validSignature(body, req.Headers["x-hub-signature-256"], s.WebhookSecret) {
		return reply(http.StatusUnauthorized), nil
	}
	if req.Headers["x-github-event"] != "workflow_job" {
		return reply(http.StatusNoContent), nil
	}
	var e jobEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return reply(http.StatusBadRequest), nil
	}
	if !wanted(e) {
		return reply(http.StatusNoContent), nil
	}

	jit, err := jitConfig(ctx, s.Token, e.Repository.FullName, fmt.Sprintf("microvm-%d", e.WorkflowJob.ID))
	if err != nil {
		return reply(http.StatusBadGateway), err
	}

	name := os.Getenv("JIT_PREFIX") + rand.Text()
	if _, err := h.secrets.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: &name, SecretString: &jit}); err != nil {
		return reply(http.StatusBadGateway), err
	}
	out, err := h.microvms.RunMicrovm(ctx, &lambdamicrovms.RunMicrovmInput{
		ImageIdentifier:          aws.String(os.Getenv("IMAGE_ARN")),
		ExecutionRoleArn:         aws.String(os.Getenv("EXECUTION_ROLE_ARN")),
		MaximumDurationInSeconds: aws.Int32(3600),
		RunHookPayload:           &name,
		Logging:                  &types.LoggingMemberCloudWatch{Value: types.CloudWatchLogging{LogGroup: aws.String(os.Getenv("LOG_GROUP"))}},
	})
	if err != nil {
		h.secrets.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: &name, ForceDeleteWithoutRecovery: aws.Bool(true)})
		return reply(http.StatusBadGateway), err
	}
	log.Printf("job %d (%s): started %s", e.WorkflowJob.ID, e.Repository.FullName, aws.ToString(out.MicrovmId))
	return reply(http.StatusAccepted), nil
}

func (h handler) secret(ctx context.Context) (secret, error) {
	out, err := h.secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(os.Getenv("SECRET_ARN"))})
	if err != nil {
		return secret{}, err
	}
	var s secret
	return s, json.Unmarshal([]byte(aws.ToString(out.SecretString)), &s)
}

func validSignature(body []byte, header, key string) bool {
	if key == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(body)
	return hmac.Equal([]byte(header), []byte("sha256="+hex.EncodeToString(mac.Sum(nil))))
}

func wanted(e jobEvent) bool {
	return e.Action == "queued" && slices.Contains(e.WorkflowJob.Labels, label)
}

// Registers a single-use runner and returns encoded config.
func jitConfig(ctx context.Context, token, repo, name string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"name":            name,
		"runner_group_id": 1, // the default group
		"labels":          []string{label},
		"work_folder":     "_work",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.github.com/repos/"+repo+"/actions/runners/generate-jitconfig", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Config  string `json:"encoded_jit_config"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("generate-jitconfig: %s: %s", resp.Status, out.Message)
	}
	return out.Config, nil
}

func reply(code int) events.LambdaFunctionURLResponse {
	return events.LambdaFunctionURLResponse{StatusCode: code}
}
