// Package setup builds the app from environment variables, for both the local
// server and Lambda.
package setup

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/Kushaghra/card-preapproval/internal/api"
	"github.com/Kushaghra/card-preapproval/internal/app"
	"github.com/Kushaghra/card-preapproval/internal/bureau"
	"github.com/Kushaghra/card-preapproval/internal/credit"
	"github.com/Kushaghra/card-preapproval/internal/store"
)

// Handler uses the DynamoDB table named in TABLE_NAME, or memory if it is not
// set. The AWS SDK reads its own settings, such as AWS_REGION and
// AWS_ENDPOINT_URL_DYNAMODB.
func Handler(ctx context.Context, log *slog.Logger) (http.Handler, error) {
	var st store.Store = store.NewMemory()
	if table := os.Getenv("TABLE_NAME"); table != "" {
		cfg, err := config.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, fmt.Errorf("AWS settings: %w", err)
		}
		st = store.NewDynamo(dynamodb.NewFromConfig(cfg), table)
	}
	sandbox := bureau.NewSandbox()
	svc := &app.Service{Policy: credit.DefaultPolicy(), Bureau: sandbox, Store: st, Now: time.Now}
	return api.New(svc, sandbox.People(), log), nil
}
