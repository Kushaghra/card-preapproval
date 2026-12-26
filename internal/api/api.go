// Package api is the HTTP layer: it validates input, calls the service and
// turns errors into responses.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/app"
	"github.com/Kushaghra/card-preapproval/internal/bureau"
	"github.com/Kushaghra/card-preapproval/internal/credit"
	"github.com/Kushaghra/card-preapproval/internal/store"
)

const maxBody = 4 << 10

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

type server struct {
	svc    *app.Service
	people []bureau.Person
	log    *slog.Logger
}

// New returns the API as a standard http.Handler, so the same code runs in a
// local server, in tests and in AWS Lambda.
func New(svc *app.Service, people []bureau.Person, log *slog.Logger) http.Handler {
	s := &server{svc, people, log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/test-people", s.testPeople)
	mux.HandleFunc("POST /api/pre-approvals", s.create)
	mux.HandleFunc("GET /api/pre-approvals/{id}", s.get)
	mux.HandleFunc("POST /api/pre-approvals/{id}/application", s.apply)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		fail(w, http.StatusNotFound, "not_found", "There is nothing at this address.", nil)
	})
	return s.middleware(mux)
}

type checkResponse struct {
	ID            string                `json:"id"`
	CreatedAt     time.Time             `json:"createdAt"`
	ExpiresAt     time.Time             `json:"expiresAt"`
	PersonID      string                `json:"personId"`
	Applicant     credit.Applicant      `json:"applicant"`
	PolicyVersion string                `json:"policyVersion"`
	Cards         []credit.CardDecision `json:"cards"`
	Application   *store.Application    `json:"application"`
}

func toResponse(c store.Check) checkResponse {
	return checkResponse{c.ID, c.CreatedAt, c.ExpiresAt, c.PersonID, c.Applicant,
		c.Decision.PolicyVersion, c.Decision.Cards, c.Application}
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]string{"status": "ok", "policyVersion": s.svc.Policy.Version})
}

func (s *server) testPeople(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, s.people)
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if !keyPattern.MatchString(key) {
		fail(w, http.StatusBadRequest, "bad_idempotency_key",
			"Send an Idempotency-Key header of 16 to 64 letters, digits, dashes or underscores.", nil)
		return
	}
	// Pointers tell a missing number apart from a real zero.
	var in struct {
		PersonID       string `json:"personId"`
		Age            *int   `json:"age"`
		Province       string `json:"province"`
		AnnualIncome   *int   `json:"annualIncome"`
		MonthlyHousing *int   `json:"monthlyHousing"`
	}
	if !decode(w, r, &in) {
		return
	}

	fields := map[string]string{}
	if in.PersonID == "" {
		fields["personId"] = "Choose a test person."
	}
	if _, ok := credit.AgeOfMajority[in.Province]; !ok {
		fields["province"] = "Choose a province or territory."
	}
	number := func(name string, v *int, lo, hi int, msg string) int {
		if v == nil || *v < lo || *v > hi {
			fields[name] = msg
			return 0
		}
		return *v
	}
	req := app.Request{PersonID: in.PersonID, Applicant: credit.Applicant{
		Province:       in.Province,
		Age:            number("age", in.Age, 13, 120, "Enter an age from 13 to 120."),
		AnnualIncome:   number("annualIncome", in.AnnualIncome, 0, 10_000_000, "Enter a yearly income from $0 to $10,000,000, in whole dollars."),
		MonthlyHousing: number("monthlyHousing", in.MonthlyHousing, 0, 100_000, "Enter a monthly amount from $0 to $100,000, in whole dollars."),
	}}
	if len(fields) > 0 {
		fail(w, http.StatusUnprocessableEntity, "invalid_fields", "Some answers need fixing.", fields)
		return
	}

	c, err := s.svc.Check(r.Context(), key, req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/pre-approvals/"+c.ID)
	reply(w, http.StatusCreated, toResponse(c))
}

func (s *server) get(w http.ResponseWriter, r *http.Request) {
	c, err := s.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	reply(w, http.StatusOK, toResponse(c))
}

func (s *server) apply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CardID string `json:"cardId"`
	}
	if !decode(w, r, &in) {
		return
	}
	a, err := s.svc.Apply(r.Context(), r.PathValue("id"), in.CardID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	reply(w, http.StatusCreated, a)
}

// fail maps a service error to a response. Anything unexpected is logged and
// reported without its details.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, bureau.ErrUnknown):
		fail(w, http.StatusUnprocessableEntity, "invalid_fields", "Some answers need fixing.",
			map[string]string{"personId": "Choose a test person from the list."})
	case errors.Is(err, bureau.ErrUnavailable):
		w.Header().Set("Retry-After", "30")
		fail(w, http.StatusServiceUnavailable, "bureau_unavailable",
			"The credit bureau is not answering, so no check was made. Try again in a minute.", nil)
	case errors.Is(err, app.ErrKeyReused):
		fail(w, http.StatusUnprocessableEntity, "idempotency_key_reused",
			"This Idempotency-Key was already used for different answers.", nil)
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", "We could not find this pre-approval.", nil)
	case errors.Is(err, app.ErrExpired):
		fail(w, http.StatusGone, "expired", "This pre-approval has expired. Start a new check.", nil)
	case errors.Is(err, app.ErrNotPreApproved):
		fail(w, http.StatusConflict, "not_pre_approved", "You are not pre-approved for this card.", nil)
	case errors.Is(err, app.ErrOtherCard):
		fail(w, http.StatusConflict, "already_applied", "You already applied for a different card with this pre-approval.", nil)
	default:
		s.log.ErrorContext(r.Context(), "request failed", "route", r.Pattern, "error", err.Error())
		fail(w, http.StatusInternalServerError, "internal", "Something went wrong on our side. Try again.", nil)
	}
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(into)
	if err == nil && dec.Decode(&struct{}{}) != io.EOF {
		err = errors.New("more than one JSON value")
	}
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, "too_large", "The request is too large.", nil)
	case err != nil:
		fail(w, http.StatusBadRequest, "bad_json", "The request is not valid JSON for this address.", nil)
	}
	return err == nil
}

func fail(w http.ResponseWriter, status int, code, msg string, fields map[string]string) {
	type body struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields,omitempty"`
	}
	reply(w, status, map[string]body{"error": {code, msg, fields}})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client has gone if this fails
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// middleware logs one line per request. It logs the route, not the address,
// because an address holds a check's ID and anyone with the ID can open it.
func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.log.InfoContext(r.Context(), "request", "route", r.Pattern, "status", sw.status,
			"ms", float64(time.Since(start).Microseconds())/1000)
	})
}
