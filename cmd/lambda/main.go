// Command lambda runs the API in AWS Lambda behind an API Gateway HTTP API.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/Kushaghra/card-preapproval/internal/lambdahttp"
	"github.com/Kushaghra/card-preapproval/internal/setup"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if os.Getenv("TABLE_NAME") == "" {
		log.Error("TABLE_NAME is not set")
		os.Exit(1)
	}
	handler, err := setup.Handler(context.Background(), log)
	if err != nil {
		log.Error("could not start", "error", err.Error())
		os.Exit(1)
	}
	lambda.Start(lambdahttp.Wrap(handler))
}
