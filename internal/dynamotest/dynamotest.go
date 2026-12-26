// Package dynamotest gives tests a real DynamoDB table on DynamoDB Local,
// Amazon's version of DynamoDB for development machines.
package dynamotest

import (
	"context"
	"crypto/rand"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/Kushaghra/card-preapproval/internal/store"
)

// New returns a store on a new, empty table. It skips the test when
// DYNAMODB_TEST_ENDPOINT is not set, except in CI, where that is a failure.
func New(t testing.TB) *store.Dynamo {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_TEST_ENDPOINT")
	if endpoint == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DYNAMODB_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("set DYNAMODB_TEST_ENDPOINT to run this against DynamoDB Local")
	}
	client := dynamodb.New(dynamodb.Options{
		Region:       "ca-central-1",
		BaseEndpoint: &endpoint,
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	table := "test-" + rand.Text()
	_, err := client.CreateTable(t.Context(), &dynamodb.CreateTableInput{
		TableName:            &table,
		BillingMode:          types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS}},
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
	})
	if err != nil {
		t.Fatalf("create test table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: &table})
	})
	return store.NewDynamo(client, table)
}
