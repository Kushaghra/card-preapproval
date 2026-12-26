package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/api"
	"github.com/Kushaghra/card-preapproval/internal/app"
	"github.com/Kushaghra/card-preapproval/internal/bureau"
	"github.com/Kushaghra/card-preapproval/internal/credit"
	"github.com/Kushaghra/card-preapproval/internal/dynamotest"
	"github.com/Kushaghra/card-preapproval/internal/store"
)

type harness struct {
	t    *testing.T
	h    http.Handler
	logs *bytes.Buffer
	now  time.Time
}

func newHarness(t *testing.T, st store.Store) *harness {
	hs := &harness{t: t, logs: &bytes.Buffer{}, now: time.Now()}
	sandbox := bureau.NewSandbox()
	svc := &app.Service{Policy: credit.DefaultPolicy(), Bureau: sandbox, Store: st, Now: func() time.Time { return hs.now }}
	hs.h = api.New(svc, sandbox.People(), slog.New(slog.NewTextHandler(hs.logs, nil)))
	return hs
}

func (hs *harness) do(method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	return w
}

// eachStore runs a test against memory and, when it is available, DynamoDB Local.
func eachStore(t *testing.T, test func(*testing.T, *harness)) {
	t.Run("memory", func(t *testing.T) { test(t, newHarness(t, store.NewMemory())) })
	t.Run("dynamodb", func(t *testing.T) { test(t, newHarness(t, dynamotest.New(t))) })
}

type check struct {
	ID    string `json:"id"`
	Cards []struct {
		CardID      string `json:"cardId"`
		PreApproved bool   `json:"preApproved"`
		CreditLimit int    `json:"creditLimit"`
	} `json:"cards"`
	Application *store.Application `json:"application"`
}

func parse[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var v T
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type errorBody struct {
	Error struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) errorBody {
	t.Helper()
	e := parse[errorBody](t, w, status)
	if e.Error.Code != code {
		t.Errorf("error code %q, want %q", e.Error.Code, code)
	}
	return e
}

const (
	key  = "0123456789abcdef"
	maya = `{"personId":"maya","age":34,"province":"ON","annualIncome":92000,"monthlyHousing":1850}`
)

func (hs *harness) checkMaya() check {
	hs.t.Helper()
	return parse[check](hs.t, hs.do("POST", "/api/pre-approvals", key, maya), 201)
}

func TestCheckThenApply(t *testing.T) { eachStore(t, testCheckThenApply) }

func testCheckThenApply(t *testing.T, hs *harness) {
	c := hs.checkMaya()
	if len(c.Cards) != 3 || !c.Cards[0].PreApproved {
		t.Fatalf("unexpected cards: %+v", c.Cards)
	}
	path := "/api/pre-approvals/" + c.ID
	first := parse[store.Application](t, hs.do("POST", path+"/application", "", `{"cardId":"travel"}`), 201)
	if first.CreditLimit != c.Cards[0].CreditLimit {
		t.Errorf("applied for $%d, was offered $%d", first.CreditLimit, c.Cards[0].CreditLimit)
	}
	again := parse[store.Application](t, hs.do("POST", path+"/application", "", `{"cardId":"travel"}`), 201)
	if again != first {
		t.Errorf("second application %+v, want the first %+v", again, first)
	}
	wantError(t, hs.do("POST", path+"/application", "", `{"cardId":"everyday"}`), 409, "already_applied")

	saved := parse[check](t, hs.do("GET", path, "", ""), 200)
	if saved.Application == nil || *saved.Application != first {
		t.Errorf("saved application %+v, want %+v", saved.Application, first)
	}
}

// One outcome for each test person, so a policy change cannot go unnoticed.
func TestEveryTestPerson(t *testing.T) {
	want := map[string]string{
		"maya":   "travel:18400 everyday:10000 secured:1500",
		"daniel": "everyday:3600 secured:1500",
		"priya":  "secured:1500",
		"marcus": "",
		"elise":  "secured:1500",
		"tom":    "",
		"outage": "unavailable",
	}
	hs := newHarness(t, store.NewMemory())
	people := parse[[]bureau.Person](t, hs.do("GET", "/api/test-people", "", ""), 200)
	if len(people) != len(want) {
		t.Fatalf("%d people, want %d", len(people), len(want))
	}
	for _, p := range people {
		t.Run(p.ID, func(t *testing.T) {
			d := p.Defaults
			w := hs.do("POST", "/api/pre-approvals", "key-for-person-"+p.ID, fmt.Sprintf(
				`{"personId":%q,"age":%d,"province":%q,"annualIncome":%d,"monthlyHousing":%d}`,
				p.ID, d.Age, d.Province, d.AnnualIncome, d.MonthlyHousing))
			if p.ID == "outage" {
				wantError(t, w, 503, "bureau_unavailable")
				return
			}
			var got []string
			for _, c := range parse[check](t, w, 201).Cards {
				if c.PreApproved {
					got = append(got, fmt.Sprintf("%s:%d", c.CardID, c.CreditLimit))
				}
			}
			if s := strings.Join(got, " "); s != want[p.ID] {
				t.Errorf("offers %q, want %q", s, want[p.ID])
			}
		})
	}
}

func TestSimultaneousRetriesMakeOneCheck(t *testing.T) {
	eachStore(t, func(t *testing.T, hs *harness) {
		ids := make([]string, 50)
		var wg sync.WaitGroup
		for i := range ids {
			wg.Go(func() {
				w := hs.do("POST", "/api/pre-approvals", key, maya)
				var c check
				if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != 201 {
					t.Errorf("status %d: %s", w.Code, w.Body)
				}
				ids[i] = c.ID
			})
		}
		wg.Wait()
		for _, id := range ids {
			if id != ids[0] {
				t.Fatalf("got different checks: %s and %s", ids[0], id)
			}
		}
	})
}

func TestKeyCannotBeReusedForOtherAnswers(t *testing.T) {
	hs := newHarness(t, store.NewMemory())
	hs.checkMaya()
	other := strings.Replace(maya, "92000", "93000", 1)
	wantError(t, hs.do("POST", "/api/pre-approvals", key, other), 422, "idempotency_key_reused")
}

func TestExpiry(t *testing.T) {
	hs := newHarness(t, store.NewMemory())
	c := hs.checkMaya()
	hs.now = hs.now.AddDate(0, 0, 30).Add(-time.Minute)
	parse[check](t, hs.do("GET", "/api/pre-approvals/"+c.ID, "", ""), 200)
	hs.now = hs.now.Add(time.Minute)
	wantError(t, hs.do("GET", "/api/pre-approvals/"+c.ID, "", ""), 410, "expired")
	wantError(t, hs.do("POST", "/api/pre-approvals/"+c.ID+"/application", "", `{"cardId":"travel"}`), 410, "expired")
}

func TestApplyNeedsAPreApproval(t *testing.T) {
	hs := newHarness(t, store.NewMemory())
	body := `{"personId":"priya","age":29,"province":"AB","annualIncome":68000,"monthlyHousing":1500}`
	c := parse[check](t, hs.do("POST", "/api/pre-approvals", key, body), 201)
	for _, card := range []string{"travel", "made-up", ""} {
		wantError(t, hs.do("POST", "/api/pre-approvals/"+c.ID+"/application", "", `{"cardId":"`+card+`"}`), 409, "not_pre_approved")
	}
	wantError(t, hs.do("POST", "/api/pre-approvals/nope/application", "", `{"cardId":"travel"}`), 404, "not_found")
}

func TestBadRequests(t *testing.T) {
	tests := []struct {
		name, key, body string
		status          int
		code            string
		fields          []string
	}{
		{"no key", "", maya, 400, "bad_idempotency_key", nil},
		{"short key", "abc", maya, 400, "bad_idempotency_key", nil},
		{"not json", key, "hello", 400, "bad_json", nil},
		{"two values", key, maya + maya, 400, "bad_json", nil},
		{"unknown field", key, `{"sin":"000000000"}`, 400, "bad_json", nil},
		{"decimal", key, strings.Replace(maya, "1850", "1850.5", 1), 400, "bad_json", nil},
		{"huge", key, `{"personId":"` + strings.Repeat("a", 5000) + `"}`, 413, "too_large", nil},
		{"empty", key, `{}`, 422, "invalid_fields", []string{"personId", "age", "province", "annualIncome", "monthlyHousing"}},
		{"negative income", key, strings.Replace(maya, "92000", "-1", 1), 422, "invalid_fields", []string{"annualIncome"}},
		{"unknown person", key, strings.Replace(maya, "maya", "zoe", 1), 422, "invalid_fields", []string{"personId"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hs := newHarness(t, store.NewMemory())
			e := wantError(t, hs.do("POST", "/api/pre-approvals", tt.key, tt.body), tt.status, tt.code)
			if len(e.Error.Fields) != len(tt.fields) {
				t.Errorf("fields %v, want %v", e.Error.Fields, tt.fields)
			}
			for _, f := range tt.fields {
				if e.Error.Fields[f] == "" {
					t.Errorf("no message for %s", f)
				}
			}
		})
	}
}

type brokenStore struct{ store.Store }

func (brokenStore) FindKey(context.Context, string) (store.Key, error) {
	return store.Key{}, errors.New("table secret-table is on fire")
}

func TestUnexpectedErrorsAreLoggedButNotShown(t *testing.T) {
	hs := newHarness(t, brokenStore{})
	w := hs.do("POST", "/api/pre-approvals", key, maya)
	wantError(t, w, 500, "internal")
	if strings.Contains(w.Body.String(), "secret-table") {
		t.Error("the response shows internal details")
	}
	if !strings.Contains(hs.logs.String(), "secret-table") {
		t.Error("the error was not logged")
	}
}

func TestLogsLeaveOutIDsAndAnswers(t *testing.T) {
	hs := newHarness(t, store.NewMemory())
	c := hs.checkMaya()
	hs.do("GET", "/api/pre-approvals/"+c.ID, "", "")
	logs := hs.logs.String()
	if !strings.Contains(logs, "GET /api/pre-approvals/{id}") {
		t.Fatalf("route missing from logs: %s", logs)
	}
	for _, private := range []string{c.ID, "92000", key} {
		if strings.Contains(logs, private) {
			t.Errorf("logs contain %q", private)
		}
	}
}
