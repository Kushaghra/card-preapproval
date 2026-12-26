package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Dynamo uses one table with a string partition key "pk":
//
//	CHECK#<id>   a check, its decision and any application
//	KEY#<value>  an idempotency key pointing at its check
//
// DynamoDB deletes both after the time in "ttl".
type Dynamo struct {
	client *dynamodb.Client
	table  string
}

func NewDynamo(client *dynamodb.Client, table string) *Dynamo {
	return &Dynamo{client: client, table: table}
}

type checkItem struct {
	PK  string `dynamodbav:"pk"`
	TTL int64  `dynamodbav:"ttl"`
	Check
}

type keyItem struct {
	PK          string `dynamodbav:"pk"`
	TTL         int64  `dynamodbav:"ttl"`
	RequestHash string `dynamodbav:"requestHash"`
	CheckID     string `dynamodbav:"checkId"`
}

func pk(kind, id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: kind + "#" + id}}
}

func (d *Dynamo) Create(ctx context.Context, c Check, k Key) error {
	ttl := c.ExpiresAt.Unix()
	check, err := attributevalue.MarshalMap(checkItem{PK: "CHECK#" + c.ID, TTL: ttl, Check: c})
	if err != nil {
		return fmt.Errorf("encode check: %w", err)
	}
	key, err := attributevalue.MarshalMap(keyItem{PK: "KEY#" + k.Value, TTL: ttl, RequestHash: k.RequestHash, CheckID: k.CheckID})
	if err != nil {
		return fmt.Errorf("encode key: %w", err)
	}
	unused := aws.String("attribute_not_exists(pk)")
	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{TableName: &d.table, Item: key, ConditionExpression: unused}},
			{Put: &types.Put{TableName: &d.table, Item: check, ConditionExpression: unused}},
		},
	})
	var canceled *types.TransactionCanceledException
	if errors.As(err, &canceled) && len(canceled.CancellationReasons) > 0 {
		switch aws.ToString(canceled.CancellationReasons[0].Code) {
		// A conflict means another request is writing the same key right now.
		case "ConditionalCheckFailed", "TransactionConflict":
			return ErrKeyUsed
		}
	}
	if err != nil {
		return fmt.Errorf("save check: %w", err)
	}
	return nil
}

func (d *Dynamo) FindKey(ctx context.Context, value string) (Key, error) {
	var it keyItem
	if err := d.get(ctx, pk("KEY", value), &it); err != nil {
		return Key{}, err
	}
	return Key{Value: value, RequestHash: it.RequestHash, CheckID: it.CheckID}, nil
}

func (d *Dynamo) Get(ctx context.Context, id string) (Check, error) {
	var it checkItem
	if err := d.get(ctx, pk("CHECK", id), &it); err != nil {
		return Check{}, err
	}
	return it.Check, nil
}

func (d *Dynamo) get(ctx context.Context, key map[string]types.AttributeValue, into any) error {
	// A strongly consistent read, so a retry always sees the first request's result.
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: &d.table, Key: key, ConsistentRead: aws.Bool(true)})
	if err != nil {
		return fmt.Errorf("read item: %w", err)
	}
	if out.Item == nil {
		return ErrNotFound
	}
	if err := attributevalue.UnmarshalMap(out.Item, into); err != nil {
		return fmt.Errorf("decode item: %w", err)
	}
	return nil
}

func (d *Dynamo) Apply(ctx context.Context, id string, a Application) error {
	value, err := attributevalue.Marshal(a)
	if err != nil {
		return fmt.Errorf("encode application: %w", err)
	}
	_, err = d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &d.table,
		Key:                 pk("CHECK", id),
		UpdateExpression:    aws.String("SET application = :a"),
		ConditionExpression: aws.String("attribute_exists(pk) AND attribute_not_exists(application)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":a": value,
		},
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	})
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		if failed.Item == nil {
			return ErrNotFound
		}
		return ErrAlreadyApplied
	}
	if err != nil {
		return fmt.Errorf("save application: %w", err)
	}
	return nil
}
