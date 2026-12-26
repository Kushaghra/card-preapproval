package lambdahttp

import (
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestWrap(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen", r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Idempotency-Key"))
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write(b)
	})
	e := events.APIGatewayV2HTTPRequest{
		RawPath: "/api/x", RawQueryString: "a=1", Headers: map[string]string{"idempotency-key": "k"}, Body: "héllo",
	}
	e.RequestContext.HTTP.Method = "POST"
	encoded := e
	encoded.Body, encoded.IsBase64Encoded = base64.StdEncoding.EncodeToString([]byte(e.Body)), true

	for name, e := range map[string]events.APIGatewayV2HTTPRequest{"plain": e, "base64": encoded} {
		out, err := Wrap(h)(t.Context(), e)
		if err != nil || out.StatusCode != http.StatusTeapot || out.Body != "héllo" || out.Headers["X-Seen"] != "POST /api/x?a=1 k" {
			t.Errorf("%s: %+v, %v", name, out, err)
		}
	}

	e.Body, e.IsBase64Encoded = "!!", true
	if out, _ := Wrap(h)(t.Context(), e); out.StatusCode != http.StatusBadRequest {
		t.Errorf("bad base64 gave %d", out.StatusCode)
	}
}
