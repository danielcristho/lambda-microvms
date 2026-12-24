// Command api manages groups, membership, and one Lambda MicroVM per room.
// API Gateway has already checked the Cognito ID token before this runs.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms"
	"github.com/aws/aws-sdk-go-v2/service/lambdamicrovms/types"
)

var (
	vmClient  *lambdamicrovms.Client
	ddbClient *dynamodb.Client
	tableName string
)

type roomInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func jsonResp(status int, body any) events.APIGatewayV2HTTPResponse {
	b, _ := json.Marshal(body)
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Body:       string(b),
		Headers:    map[string]string{"Content-Type": "application/json"},
	}
}

func newGroupID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isAlive(ctx context.Context, id string) bool {
	if id == "" {
		return false
	}
	vm, err := vmClient.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: &id})
	if err != nil {
		return false
	}
	switch vm.State {
	case types.MicrovmStatePending, types.MicrovmStateRunning, types.MicrovmStateSuspending, types.MicrovmStateSuspended:
		return true
	}
	return false
}

func startMicrovm(ctx context.Context) (string, error) {
	image := os.Getenv("ROOM_IMAGE_ARN")
	run, err := vmClient.RunMicrovm(ctx, &lambdamicrovms.RunMicrovmInput{
		ImageIdentifier:          &image,
		ExecutionRoleArn:         aws.String(os.Getenv("ROOM_ROLE_ARN")),
		MaximumDurationInSeconds: aws.Int32(8 * 3600),
		IdlePolicy: &types.IdlePolicy{
			MaxIdleDurationSeconds:   aws.Int32(600),
			SuspendedDurationSeconds: aws.Int32(3600),
			AutoResumeEnabled:        aws.Bool(true),
		},
		Logging: &types.LoggingMemberCloudWatch{Value: types.CloudWatchLogging{LogGroup: aws.String(os.Getenv("ROOM_LOG_GROUP"))}},
	})
	if err != nil {
		return "", err
	}
	return aws.ToString(run.MicrovmId), nil
}

func getMeta(ctx context.Context, groupID string) (name string, vmID string, err error) {
	out, err := ddbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &tableName,
		Key: map[string]ddbtypes.AttributeValue{
			"pk": &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + groupID},
			"sk": &ddbtypes.AttributeValueMemberS{Value: "META"},
		},
	})
	if err != nil || out.Item == nil {
		return "", "", err
	}
	var item struct {
		Name      string `dynamodbav:"name"`
		MicrovmID string `dynamodbav:"microvmId"`
	}
	_ = attributevalue.UnmarshalMap(out.Item, &item)
	return item.Name, item.MicrovmID, nil
}

func saveRoomVM(ctx context.Context, groupID, name, vmID string) error {
	_, err := ddbClient.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &tableName,
		Key: map[string]ddbtypes.AttributeValue{
			"pk": &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + groupID},
			"sk": &ddbtypes.AttributeValueMemberS{Value: "META"},
		},
		UpdateExpression: aws.String("SET #n = :n, microvmId = :v"),
		ExpressionAttributeNames: map[string]string{
			"#n": "name",
		},
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":n": &ddbtypes.AttributeValueMemberS{Value: name},
			":v": &ddbtypes.AttributeValueMemberS{Value: vmID},
		},
	})
	return err
}

func isMember(ctx context.Context, groupID, username string) (bool, error) {
	out, err := ddbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &tableName,
		Key: map[string]ddbtypes.AttributeValue{
			"pk": &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + groupID},
			"sk": &ddbtypes.AttributeValueMemberS{Value: "MEMBER#" + username},
		},
	})
	if err != nil {
		return false, err
	}
	return out.Item != nil, nil
}

func addMember(ctx context.Context, groupID, groupName, username string) error {
	_, err := ddbClient.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []ddbtypes.TransactWriteItem{
			{Put: &ddbtypes.Put{
				TableName: &tableName,
				Item: map[string]ddbtypes.AttributeValue{
					"pk":   &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + groupID},
					"sk":   &ddbtypes.AttributeValueMemberS{Value: "MEMBER#" + username},
					"name": &ddbtypes.AttributeValueMemberS{Value: groupName},
				},
			}},
			{Put: &ddbtypes.Put{
				TableName: &tableName,
				Item: map[string]ddbtypes.AttributeValue{
					"pk":      &ddbtypes.AttributeValueMemberS{Value: "USER#" + username},
					"sk":      &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + groupID},
					"groupId": &ddbtypes.AttributeValueMemberS{Value: groupID},
					"name":    &ddbtypes.AttributeValueMemberS{Value: groupName},
				},
			}},
		},
	})
	return err
}

func listGroups(ctx context.Context, username string) ([]roomInfo, error) {
	rooms := []roomInfo{{ID: "lobby", Name: "Lobby"}}
	out, err := ddbClient.Query(ctx, &dynamodb.QueryInput{
		TableName:              &tableName,
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :sk)"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":pk": &ddbtypes.AttributeValueMemberS{Value: "USER#" + username},
			":sk": &ddbtypes.AttributeValueMemberS{Value: "GROUP#"},
		},
	})
	if err != nil {
		return nil, err
	}
	for _, it := range out.Items {
		var row struct {
			GroupID string `dynamodbav:"groupId"`
			Name    string `dynamodbav:"name"`
		}
		if err := attributevalue.UnmarshalMap(it, &row); err == nil && row.GroupID != "" {
			rooms = append(rooms, roomInfo{ID: row.GroupID, Name: row.Name})
		}
	}
	return rooms, nil
}

// createGroup creates a new group with the given name and owner, and returns the group ID and name. Store to dynamodb.
func createGroup(ctx context.Context, owner, name string) (roomInfo, error) {
	id := newGroupID()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := ddbClient.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []ddbtypes.TransactWriteItem{
			{Put: &ddbtypes.Put{
				TableName: &tableName,
				Item: map[string]ddbtypes.AttributeValue{
					"pk":        &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + id},
					"sk":        &ddbtypes.AttributeValueMemberS{Value: "META"},
					"name":      &ddbtypes.AttributeValueMemberS{Value: name},
					"owner":     &ddbtypes.AttributeValueMemberS{Value: owner},
					"createdAt": &ddbtypes.AttributeValueMemberS{Value: now},
					// "updatedAt": &ddbtypes.AttributeValueMemberS{Value: now},
				},
			}},
			{Put: &ddbtypes.Put{
				TableName: &tableName,
				Item: map[string]ddbtypes.AttributeValue{
					"pk":   &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + id},
					"sk":   &ddbtypes.AttributeValueMemberS{Value: "MEMBER#" + owner},
					"name": &ddbtypes.AttributeValueMemberS{Value: name},
				},
			}},
			{Put: &ddbtypes.Put{
				TableName: &tableName,
				Item: map[string]ddbtypes.AttributeValue{
					"pk":      &ddbtypes.AttributeValueMemberS{Value: "USER#" + owner},
					"sk":      &ddbtypes.AttributeValueMemberS{Value: "GROUP#" + id},
					"groupId": &ddbtypes.AttributeValueMemberS{Value: id},
					"name":    &ddbtypes.AttributeValueMemberS{Value: name},
				},
			}},
		},
	})
	return roomInfo{ID: id, Name: name}, err
}

func waitAndToken(ctx context.Context, groupID, name, vmID string) (map[string]string, error) {
	for start := time.Now(); ; time.Sleep(500 * time.Millisecond) {
		vm, err := vmClient.GetMicrovm(ctx, &lambdamicrovms.GetMicrovmInput{MicrovmIdentifier: &vmID})
		if err != nil {
			return nil, err
		}
		if vm.State != types.MicrovmStatePending && aws.ToString(vm.Endpoint) != "" {
			tok, err := vmClient.CreateMicrovmAuthToken(ctx, &lambdamicrovms.CreateMicrovmAuthTokenInput{
				MicrovmIdentifier:   &vmID,
				ExpirationInMinutes: aws.Int32(60),
				AllowedPorts:        []types.PortSpecification{&types.PortSpecificationMemberPort{Value: 8080}},
			})
			if err != nil {
				return nil, err
			}
			return map[string]string{
				"room":     groupID,
				"name":     name,
				"endpoint": strings.TrimPrefix(aws.ToString(vm.Endpoint), "https://"),
				"token":    tok.AuthToken["X-aws-proxy-auth"],
			}, nil
		}
		if time.Since(start) > 20*time.Second {
			return nil, fmt.Errorf("%s still %s after 20s", vmID, vm.State)
		}
	}
}

func joinRoom(ctx context.Context, groupID, user string) (events.APIGatewayV2HTTPResponse, error) {
	name := "Lobby"
	if groupID != "lobby" {
		ok, err := isMember(ctx, groupID, user)
		if err != nil {
			log.Printf("membership check failed for %s/%s: %v", user, groupID, err)
			return jsonResp(500, map[string]string{"error": "failed to check membership"}), nil
		}
		if !ok {
			return jsonResp(403, map[string]string{"error": "not a member of this group"}), nil
		}
	}
	metaName, vmID, err := getMeta(ctx, groupID)
	if err != nil {
		log.Printf("getMeta failed for %s: %v", groupID, err)
		return jsonResp(500, map[string]string{"error": "failed to load room"}), nil
	}
	if metaName != "" {
		name = metaName
	}
	if !isAlive(ctx, vmID) {
		vmID, err = startMicrovm(ctx)
		if err != nil {
			log.Printf("startMicrovm failed for %s: %v", groupID, err)
			return jsonResp(503, map[string]string{"error": "room is not available"}), nil
		}
		if err := saveRoomVM(ctx, groupID, name, vmID); err != nil {
			log.Printf("saveRoomVM failed for %s/%s: %v", groupID, vmID, err)
			return jsonResp(500, map[string]string{"error": "failed to save room"}), nil
		}
		log.Printf("started room %s on %s", groupID, vmID)
	}
	body, err := waitAndToken(ctx, groupID, name, vmID)
	if err != nil {
		log.Printf("join failed for %s/%s: %v", user, groupID, err)
		return jsonResp(503, map[string]string{"error": "room is not available"}), nil
	}
	log.Printf("%s joined %s (%s)", user, groupID, vmID)
	return jsonResp(200, body), nil
}

func handler(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	user := req.RequestContext.Authorizer.JWT.Claims["cognito:username"]
	route := req.RouteKey
	switch route {
	case "POST /lobby/join":
		return joinRoom(ctx, "lobby", user)
	case "GET /groups":
		rooms, err := listGroups(ctx, user)
		if err != nil {
			log.Printf("listGroups failed for %s: %v", user, err)
			return jsonResp(500, map[string]string{"error": "failed to list groups"}), nil
		}
		return jsonResp(200, map[string]any{"groups": rooms}), nil
	case "POST /groups":
		var in struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(req.Body), &in); err != nil {
			return jsonResp(400, map[string]string{"error": "invalid json"}), nil
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len(name) > 40 {
			return jsonResp(400, map[string]string{"error": "group name must be 1-40 chars"}), nil
		}
		room, err := createGroup(ctx, user, name)
		if err != nil {
			log.Printf("createGroup failed for %s: %v", user, err)
			return jsonResp(500, map[string]string{"error": "failed to create group"}), nil
		}
		log.Printf("%s created group %s (%s)", user, room.ID, room.Name)
		return jsonResp(201, room), nil
	case "POST /groups/{id}/invite":
		groupID := req.PathParameters["id"]
		if groupID == "" || groupID == "lobby" {
			return jsonResp(400, map[string]string{"error": "invalid group"}), nil
		}
		ok, err := isMember(ctx, groupID, user)
		if err != nil {
			return jsonResp(500, map[string]string{"error": "failed to check membership"}), nil
		}
		if !ok {
			return jsonResp(403, map[string]string{"error": "not a member of this group"}), nil
		}
		var in struct {
			Username string `json:"username"`
		}
		if err := json.Unmarshal([]byte(req.Body), &in); err != nil {
			return jsonResp(400, map[string]string{"error": "invalid json"}), nil
		}
		target := strings.TrimSpace(in.Username)
		if target == "" {
			return jsonResp(400, map[string]string{"error": "username is required"}), nil
		}
		name, _, err := getMeta(ctx, groupID)
		if err != nil || name == "" {
			return jsonResp(404, map[string]string{"error": "group not found"}), nil
		}
		if err := addMember(ctx, groupID, name, target); err != nil {
			log.Printf("invite failed %s -> %s (%s): %v", user, target, groupID, err)
			return jsonResp(500, map[string]string{"error": "failed to invite user"}), nil
		}
		log.Printf("%s invited %s to %s", user, target, groupID)
		return jsonResp(200, map[string]any{"ok": true, "username": target}), nil
	case "POST /groups/{id}/join":
		groupID := req.PathParameters["id"]
		if groupID == "" {
			return jsonResp(400, map[string]string{"error": "invalid group"}), nil
		}
		return joinRoom(ctx, groupID, user)
	default:
		return jsonResp(404, map[string]string{"error": "not found"}), errors.New("unknown route: " + route)
	}
}

func main() {
	tableName = os.Getenv("ROOMS_TABLE")
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	vmClient = lambdamicrovms.NewFromConfig(cfg)
	ddbClient = dynamodb.NewFromConfig(cfg)
	lambda.Start(handler)
}
