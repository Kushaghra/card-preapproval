// Package bureau stands in for a credit bureau. It holds a handful of made-up
// people, so the app never needs a real person's identity or credit file.
package bureau

import (
	"context"
	"errors"

	"github.com/Kushaghra/card-preapproval/internal/credit"
)

var (
	ErrUnknown     = errors.New("no such test person")
	ErrUnavailable = errors.New("credit bureau is unavailable")
)

// Person is one made-up applicant and a starting point for the form.
type Person struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	About    string           `json:"about"`
	Defaults credit.Applicant `json:"defaults"`
}

type entry struct {
	person Person
	report credit.Report
	down   bool
}

// Sandbox answers from a fixed list.
type Sandbox struct{ entries []entry }

func NewSandbox() *Sandbox {
	person := func(id, name, about string, age int, prov string, income, housing int) Person {
		return Person{id, name, about, credit.Applicant{Age: age, Province: prov, AnnualIncome: income, MonthlyHousing: housing}}
	}
	return &Sandbox{entries: []entry{
		{person: person("maya", "Maya", "Long, clean credit history", 34, "ON", 92_000, 1_850),
			report: credit.Report{Score: 768, HistoryMonths: 124, MonthlyDebt: 210, RecentInquiries: 1}},
		{person: person("daniel", "Daniel", "Student with a short history", 21, "BC", 24_000, 450),
			report: credit.Report{Score: 671, HistoryMonths: 16, MonthlyDebt: 60, RecentInquiries: 2}},
		{person: person("priya", "Priya", "New to Canada, no score yet", 29, "AB", 68_000, 1_500),
			report: credit.Report{}},
		{person: person("marcus", "Marcus", "Good score, heavy loan payments", 41, "NS", 64_000, 1_300),
			report: credit.Report{Score: 731, HistoryMonths: 150, MonthlyDebt: 1_150, RecentInquiries: 3}},
		{person: person("elise", "Élise", "Rebuilding after missed payments", 38, "QC", 47_000, 950),
			report: credit.Report{Score: 548, HistoryMonths: 88, MonthlyDebt: 240, MissedPayments: 3, RecentInquiries: 4}},
		{person: person("tom", "Tom", "Active bankruptcy", 52, "MB", 55_000, 900),
			report: credit.Report{Score: 491, HistoryMonths: 200, MonthlyDebt: 0, MissedPayments: 5, ActiveBankruptcy: true}},
		{person: person("outage", "Bureau outage", "The credit bureau does not answer", 30, "ON", 60_000, 1_200), down: true},
	}}
}

// People lists the test people without their credit reports.
func (s *Sandbox) People() []Person {
	out := make([]Person, len(s.entries))
	for i, e := range s.entries {
		out[i] = e.person
	}
	return out
}

// SoftCheck fetches a credit report.
func (s *Sandbox) SoftCheck(ctx context.Context, id string) (credit.Report, error) {
	if err := ctx.Err(); err != nil {
		return credit.Report{}, err
	}
	for _, e := range s.entries {
		if e.person.ID == id {
			if e.down {
				return credit.Report{}, ErrUnavailable
			}
			return e.report, nil
		}
	}
	return credit.Report{}, ErrUnknown
}
