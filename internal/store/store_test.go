package store_test

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/bureau"
	"github.com/Kushaghra/card-preapproval/internal/credit"
	"github.com/Kushaghra/card-preapproval/internal/dynamotest"
	"github.com/Kushaghra/card-preapproval/internal/store"
)

// Every test here runs against both stores, so they cannot drift apart.
func eachStore(t *testing.T, test func(*testing.T, store.Store)) {
	t.Run("memory", func(t *testing.T) { test(t, store.NewMemory()) })
	t.Run("dynamodb", func(t *testing.T) { test(t, dynamotest.New(t)) })
}

func sample(id string) store.Check {
	person := bureau.NewSandbox().People()[0]
	report := credit.Report{Score: 760, HistoryMonths: 96, MonthlyDebt: 200}
	now := time.Now().UTC().Truncate(time.Millisecond)
	return store.Check{
		ID: id, CreatedAt: now, ExpiresAt: now.AddDate(0, 0, 30), PersonID: person.ID,
		Applicant: person.Defaults, Report: report,
		Decision: credit.DefaultPolicy().Decide(person.Defaults, report),
	}
}

func TestSavedCheckComesBackUnchanged(t *testing.T) {
	eachStore(t, func(t *testing.T, s store.Store) {
		want := sample("a")
		key := store.Key{Value: "key-a", RequestHash: "hash", CheckID: "a"}
		if err := s.Create(t.Context(), want, key); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(t.Context(), "a")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v\nwant %+v", got, err, want)
		}
		gotKey, err := s.FindKey(t.Context(), "key-a")
		if err != nil || gotKey != key {
			t.Errorf("key %+v, %v", gotKey, err)
		}
	})
}

func TestUsedKeySavesNothing(t *testing.T) {
	eachStore(t, func(t *testing.T, s store.Store) {
		if err := s.Create(t.Context(), sample("a"), store.Key{Value: "k", CheckID: "a"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Create(t.Context(), sample("b"), store.Key{Value: "k", CheckID: "b"}); !errors.Is(err, store.ErrKeyUsed) {
			t.Errorf("err = %v, want ErrKeyUsed", err)
		}
		if _, err := s.Get(t.Context(), "b"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("second check was saved: %v", err)
		}
	})
}

func TestMissingItems(t *testing.T) {
	eachStore(t, func(t *testing.T, s store.Store) {
		if _, err := s.Get(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Get: %v", err)
		}
		if _, err := s.FindKey(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("FindKey: %v", err)
		}
		if err := s.Apply(t.Context(), "nope", store.Application{}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Apply: %v", err)
		}
	})
}

func TestOnlyOneOfManyApplicationsIsSaved(t *testing.T) {
	eachStore(t, func(t *testing.T, s store.Store) {
		if err := s.Create(t.Context(), sample("a"), store.Key{Value: "k", CheckID: "a"}); err != nil {
			t.Fatal(err)
		}
		var saved atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				err := s.Apply(t.Context(), "a", store.Application{Reference: "r", CardID: "travel", CreatedAt: time.Now().UTC()})
				switch {
				case err == nil:
					saved.Add(1)
				case !errors.Is(err, store.ErrAlreadyApplied):
					t.Errorf("unexpected error: %v", err)
				}
			})
		}
		wg.Wait()
		if saved.Load() != 1 {
			t.Errorf("%d applications saved, want 1", saved.Load())
		}
	})
}
