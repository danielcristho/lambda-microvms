// Package workload is the code measured on both Lambda Functions and MicroVMs.
package workload

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const MaxIterations = 10_000_000

type Request struct {
	Iterations int `json:"iterations"`
	// Table, when set, makes the request read a product from this
	// ProductCatalog table (AWS sample data) and count the view.
	Table string `json:"table,omitempty"`
}

type Response struct {
	InstanceID string `json:"instanceId"`
	Count      int    `json:"count"`
	DurationUs int64  `json:"durationUs"`
	Hash       string `json:"hash"`
	DBUs       int64  `json:"dbUs,omitempty"`
}

type Instance struct {
	mu    sync.Mutex
	id    string
	count int
	db    *dynamodb.Client
}

// New returns an instance. db may be nil when no request uses a table.
func New(db *dynamodb.Client) *Instance {
	i := &Instance{db: db}
	i.Reset()
	return i
}

func (i *Instance) Reset() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.id, i.count = rand.Text(), 0
	return i.id
}

func (i *Instance) Do(ctx context.Context, req Request) (Response, error) {
	if req.Iterations < 0 || req.Iterations > MaxIterations {
		return Response{}, errors.New("iterations out of range")
	}
	if req.Table != "" && i.db == nil {
		return Response{}, errors.New("no DynamoDB client")
	}

	i.mu.Lock()
	i.count++
	res := Response{InstanceID: i.id, Count: i.count}
	i.mu.Unlock()

	start := time.Now()
	sum := sha256.Sum256(nil)
	for range req.Iterations {
		sum = sha256.Sum256(sum[:])
	}
	res.DurationUs = time.Since(start).Microseconds()
	res.Hash = hex.EncodeToString(sum[:])

	if req.Table != "" {
		start := time.Now()
		if err := i.viewProduct(ctx, req.Table, res.Count); err != nil {
			return Response{}, err
		}
		res.DBUs = time.Since(start).Microseconds()
	}
	return res, nil
}

// productIDs are the items in data/ProductCatalog.json.
var productIDs = []string{"101", "102", "103", "201", "202", "203", "204", "205"}

// viewProduct reads a product and adds one to its view count, like a product page.
func (i *Instance) viewProduct(ctx context.Context, table string, n int) error {
	key := map[string]types.AttributeValue{"Id": &types.AttributeValueMemberN{Value: productIDs[n%len(productIDs)]}}
	out, err := i.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: &table, Key: key})
	if err != nil {
		return err
	}
	if out.Item == nil {
		return fmt.Errorf("product %s not found, run just seed", productIDs[n%len(productIDs)])
	}
	_, err = i.db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &table,
		Key:                       key,
		UpdateExpression:          aws.String("ADD #views :one"),
		ExpressionAttributeNames:  map[string]string{"#views": "Views"}, // VIEWS is a reserved word
		ExpressionAttributeValues: map[string]types.AttributeValue{":one": &types.AttributeValueMemberN{Value: "1"}},
	})
	return err
}
