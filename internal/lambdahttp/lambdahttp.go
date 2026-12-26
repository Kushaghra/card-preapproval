// Package lambdahttp lets a standard http.Handler answer API Gateway requests.
package lambdahttp

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// Func is the signature lambda.Start expects for an HTTP API.
type Func func(context.Context, events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error)

func Wrap(h http.Handler) Func {
	return func(ctx context.Context, e events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		body := e.Body
		if e.IsBase64Encoded {
			raw, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				return events.APIGatewayV2HTTPResponse{StatusCode: http.StatusBadRequest}, nil
			}
			body = string(raw)
		}
		url := e.RawPath
		if e.RawQueryString != "" {
			url += "?" + e.RawQueryString
		}
		r, err := http.NewRequestWithContext(ctx, e.RequestContext.HTTP.Method, url, strings.NewReader(body))
		if err != nil {
			return events.APIGatewayV2HTTPResponse{}, fmt.Errorf("build request: %w", err)
		}
		for k, v := range e.Headers {
			r.Header.Set(k, v)
		}

		rec := &recorder{header: http.Header{}, status: http.StatusOK}
		h.ServeHTTP(rec, r)

		out := events.APIGatewayV2HTTPResponse{StatusCode: rec.status, Body: rec.body.String(), Headers: map[string]string{}}
		for k, v := range rec.header {
			out.Headers[k] = strings.Join(v, ",")
		}
		return out, nil
	}
}

// recorder collects a response in memory, because Lambda returns it in one piece.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(status int)      { r.status = status }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
