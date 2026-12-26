// Package app runs a pre-approval check from start to finish.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/credit"
	"github.com/Kushaghra/card-preapproval/internal/store"
)

var (
	ErrKeyReused      = errors.New("idempotency key was used for a different request")
	ErrExpired        = errors.New("pre-approval has expired")
	ErrNotPreApproved = errors.New("not pre-approved for this card")
	ErrOtherCard      = errors.New("already applied for a different card")
)

// Request is what the person submits.
type Request struct {
	PersonID string `json:"personId"`
	credit.Applicant
}

// Bureau supplies credit reports.
type Bureau interface {
	SoftCheck(ctx context.Context, personID string) (credit.Report, error)
}

type Service struct {
	Policy credit.Policy
	Bureau Bureau
	Store  store.Store
	Now    func() time.Time
}

// Check decides which cards the person is pre-approved for and saves the
// result. Sending the same request again with the same key returns the first
// result instead of making a second check.
func (s *Service) Check(ctx context.Context, key string, req Request) (store.Check, error) {
	hash := hashRequest(req)
	if c, err := s.previous(ctx, key, hash); !errors.Is(err, store.ErrNotFound) {
		return c, err
	}

	report, err := s.Bureau.SoftCheck(ctx, req.PersonID)
	if err != nil {
		return store.Check{}, fmt.Errorf("credit report: %w", err)
	}

	now := s.Now().UTC().Truncate(time.Millisecond)
	c := store.Check{
		ID:        rand.Text(),
		CreatedAt: now,
		ExpiresAt: now.AddDate(0, 0, s.Policy.OfferValidDays),
		PersonID:  req.PersonID,
		Applicant: req.Applicant,
		Report:    report,
		Decision:  s.Policy.Decide(req.Applicant, report),
	}
	err = s.Store.Create(ctx, c, store.Key{Value: key, RequestHash: hash, CheckID: c.ID})
	if errors.Is(err, store.ErrKeyUsed) {
		// Another copy of this request got there first.
		return s.waitForPrevious(ctx, key, hash)
	}
	return c, err
}

func (s *Service) previous(ctx context.Context, key, hash string) (store.Check, error) {
	k, err := s.Store.FindKey(ctx, key)
	if err != nil {
		return store.Check{}, err
	}
	if k.RequestHash != hash {
		return store.Check{}, ErrKeyReused
	}
	return s.Store.Get(ctx, k.CheckID)
}

// waitForPrevious allows for the winning request still being mid-write.
func (s *Service) waitForPrevious(ctx context.Context, key, hash string) (store.Check, error) {
	for wait := 10 * time.Millisecond; ; wait *= 2 {
		c, err := s.previous(ctx, key, hash)
		if !errors.Is(err, store.ErrNotFound) {
			return c, err
		}
		if wait > time.Second {
			return store.Check{}, errors.New("the other request with this key did not finish")
		}
		select {
		case <-ctx.Done():
			return store.Check{}, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// Get returns a saved check. DynamoDB can take days to delete expired items,
// so the date is checked here as well.
func (s *Service) Get(ctx context.Context, id string) (store.Check, error) {
	c, err := s.Store.Get(ctx, id)
	if err == nil && !s.Now().Before(c.ExpiresAt) {
		return store.Check{}, ErrExpired
	}
	return c, err
}

// Apply turns one pre-approval into an application. Each check allows one
// application. Applying again for the same card returns the first one.
func (s *Service) Apply(ctx context.Context, id, cardID string) (store.Application, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return store.Application{}, err
	}
	if c.Application != nil {
		return sameCard(*c.Application, cardID)
	}
	limit := 0
	for _, card := range c.Decision.Cards {
		if card.CardID == cardID && card.PreApproved {
			limit = card.CreditLimit
		}
	}
	if limit == 0 {
		return store.Application{}, ErrNotPreApproved
	}

	a := store.Application{
		Reference:   "APP-" + rand.Text()[:10],
		CardID:      cardID,
		CreditLimit: limit,
		CreatedAt:   s.Now().UTC().Truncate(time.Millisecond),
	}
	err = s.Store.Apply(ctx, id, a)
	if errors.Is(err, store.ErrAlreadyApplied) {
		if c, err = s.Store.Get(ctx, id); err != nil {
			return store.Application{}, err
		}
		return sameCard(*c.Application, cardID)
	}
	return a, err
}

func sameCard(a store.Application, cardID string) (store.Application, error) {
	if a.CardID != cardID {
		return store.Application{}, ErrOtherCard
	}
	return a, nil
}

func hashRequest(r Request) string {
	b, err := json.Marshal(r)
	if err != nil {
		panic(err) // plain strings and integers always encode
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
