// Package store saves pre-approval checks. There are two versions with the
// same behaviour: Memory for local use and Dynamo for AWS.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/credit"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrKeyUsed        = errors.New("idempotency key already used")
	ErrAlreadyApplied = errors.New("already applied")
)

// Check is one saved pre-approval check with everything needed to explain it.
type Check struct {
	ID          string           `dynamodbav:"id"`
	CreatedAt   time.Time        `dynamodbav:"createdAt"`
	ExpiresAt   time.Time        `dynamodbav:"expiresAt"`
	PersonID    string           `dynamodbav:"personId"`
	Applicant   credit.Applicant `dynamodbav:"applicant"`
	Report      credit.Report    `dynamodbav:"report"`
	Decision    credit.Decision  `dynamodbav:"decision"`
	Application *Application     `dynamodbav:"application,omitempty"`
}

// Application is the one card the person went on to apply for.
type Application struct {
	Reference   string    `json:"reference" dynamodbav:"reference"`
	CardID      string    `json:"cardId" dynamodbav:"cardId"`
	CreditLimit int       `json:"creditLimit" dynamodbav:"creditLimit"`
	CreatedAt   time.Time `json:"createdAt" dynamodbav:"createdAt"`
}

// Key ties an idempotency key to the request that first used it.
type Key struct {
	Value       string
	RequestHash string
	CheckID     string
}

type Store interface {
	// Create saves the check and its key together, or neither. It returns
	// ErrKeyUsed if the key exists.
	Create(ctx context.Context, c Check, k Key) error
	// FindKey returns ErrNotFound if the key has not been used.
	FindKey(ctx context.Context, value string) (Key, error)
	Get(ctx context.Context, id string) (Check, error)
	// Apply adds the application if the check has none, and otherwise returns
	// ErrAlreadyApplied.
	Apply(ctx context.Context, id string, a Application) error
}
