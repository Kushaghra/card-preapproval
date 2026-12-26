package credit

import (
	"reflect"
	"strings"
	"testing"
)

var (
	good       = Applicant{Age: 34, Province: "ON", AnnualIncome: 90_000, MonthlyHousing: 1_800}
	goodReport = Report{Score: 760, HistoryMonths: 96, MonthlyDebt: 200, RecentInquiries: 1}
)

func cardByID(t *testing.T, d Decision, id string) CardDecision {
	t.Helper()
	for _, c := range d.Cards {
		if c.CardID == id {
			return c
		}
	}
	t.Fatalf("no card %q", id)
	return CardDecision{}
}

func failed(c CardDecision) []string {
	codes := []string{}
	for _, ch := range c.Checks {
		if !ch.Passed {
			codes = append(codes, ch.Code)
		}
	}
	return codes
}

func TestStrongApplicantGetsEveryCard(t *testing.T) {
	d := DefaultPolicy().Decide(good, goodReport)
	// By hand: 42% of $7,500 is $3,150 a month, less $2,000 of payments leaves
	// $1,150, which at 3% supports $38,333. The other caps are lower.
	want := map[string]int{"travel": 18_000, "everyday": 10_000, "secured": 1_500}
	for id, limit := range want {
		c := cardByID(t, d, id)
		if !c.PreApproved || c.CreditLimit != limit {
			t.Errorf("%s: approved=%v limit=%d, want limit %d", id, c.PreApproved, c.CreditLimit, limit)
		}
	}
}

func TestEachRuleOnTravelCard(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Applicant, *Report)
		want []string
	}{
		{"score one below", func(_ *Applicant, r *Report) { r.Score = 719 }, []string{"SCORE"}},
		{"score at minimum", func(_ *Applicant, r *Report) { r.Score = 720 }, []string{}},
		{"no score", func(_ *Applicant, r *Report) { r.Score = 0 }, []string{"SCORE"}},
		{"income one below", func(a *Applicant, _ *Report) { a.AnnualIncome = 59_999; a.MonthlyHousing = 500 }, []string{"INCOME"}},
		{"income at minimum", func(a *Applicant, _ *Report) { a.AnnualIncome = 60_000; a.MonthlyHousing = 500 }, []string{}},
		{"short history", func(_ *Applicant, r *Report) { r.HistoryMonths = 23 }, []string{"HISTORY"}},
		{"missed payment", func(_ *Applicant, r *Report) { r.MissedPayments = 1 }, []string{"MISSED_PAYMENTS"}},
		{"inquiries at maximum", func(_ *Applicant, r *Report) { r.RecentInquiries = 4 }, []string{}},
		{"too many inquiries", func(_ *Applicant, r *Report) { r.RecentInquiries = 5 }, []string{"INQUIRIES"}},
		{"bankruptcy", func(_ *Applicant, r *Report) { r.ActiveBankruptcy = true }, []string{"BANKRUPTCY"}},
		{"too much debt", func(_ *Applicant, r *Report) { r.MonthlyDebt = 1_300 }, []string{"AFFORDABILITY"}},
		{"unknown province", func(a *Applicant, _ *Report) { a.Province = "ZZ" }, []string{"AGE"}},
		{"several at once", func(a *Applicant, r *Report) { a.Age = 17; r.Score = 500; r.MissedPayments = 3 },
			[]string{"AGE", "SCORE", "MISSED_PAYMENTS"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, r := good, goodReport
			tt.edit(&a, &r)
			c := cardByID(t, DefaultPolicy().Decide(a, r), "travel")
			if got := failed(c); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("failed rules %v, want %v", got, tt.want)
			}
			if c.PreApproved != (len(tt.want) == 0) {
				t.Errorf("preApproved = %v", c.PreApproved)
			}
			for _, ch := range c.Checks {
				if ch.Passed == (ch.Message != "") {
					t.Errorf("%s: passed=%v but message=%q", ch.Code, ch.Passed, ch.Message)
				}
			}
		})
	}
}

func TestAgeOfMajorityByProvince(t *testing.T) {
	if len(AgeOfMajority) != 13 {
		t.Fatalf("%d provinces and territories, want 13", len(AgeOfMajority))
	}
	for prov, min := range AgeOfMajority {
		for age, want := range map[int]bool{min - 1: false, min: true} {
			a := good
			a.Province, a.Age = prov, age
			if got := cardByID(t, DefaultPolicy().Decide(a, goodReport), "travel").PreApproved; got != want {
				t.Errorf("%s at %d: approved=%v, want %v", prov, age, got, want)
			}
		}
	}
}

// The reasons for one card must not suggest two different incomes.
func TestSuggestedIncomeCoversTheMinimum(t *testing.T) {
	a := Applicant{Age: 21, Province: "BC", AnnualIncome: 10_000, MonthlyHousing: 450}
	for _, ch := range cardByID(t, DefaultPolicy().Decide(a, goodReport), "travel").Checks {
		if (ch.Code == "INCOME" || ch.Code == "AFFORDABILITY") && !strings.Contains(ch.Message, "$60,000") {
			t.Errorf("%s: %q does not name $60,000", ch.Code, ch.Message)
		}
	}
}

// Age and province are only asked for to check the legal age to sign. They must
// not affect an adult's result in any other way.
func TestAdultAgeAndProvinceDoNotChangeTheOutcome(t *testing.T) {
	outcome := func(a Applicant) map[string]int {
		m := map[string]int{}
		for _, c := range DefaultPolicy().Decide(a, goodReport).Cards {
			m[c.CardID] = c.CreditLimit
		}
		return m
	}
	want := outcome(good)
	for prov := range AgeOfMajority {
		for age := 19; age <= 100; age++ {
			a := good
			a.Province, a.Age = prov, age
			if got := outcome(a); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s at %d: %v, want %v", prov, age, got, want)
			}
		}
	}
}

// FuzzDecide looks for inputs that break properties every decision must have.
func FuzzDecide(f *testing.F) {
	f.Add(90_000, 1_800, 200, 760, 96, 0, 1)
	f.Add(0, 0, 0, 0, 0, 0, 0)
	f.Add(41_000, 1_400, 650, 655, 13, 1, 6)
	f.Fuzz(func(t *testing.T, income, housing, debt, score, history, missed, inquiries int) {
		bound := func(n, max int) int {
			if n < 0 {
				n = -(n + 1)
			}
			return n % (max + 1)
		}
		p := DefaultPolicy()
		a := Applicant{Age: 30, Province: "ON", AnnualIncome: bound(income, 1_000_000), MonthlyHousing: bound(housing, 50_000)}
		r := Report{Score: bound(score, 900), HistoryMonths: bound(history, 600), MonthlyDebt: bound(debt, 50_000),
			MissedPayments: bound(missed, 12), RecentInquiries: bound(inquiries, 20)}
		base := p.Decide(a, r)

		richer, indebted := a, r
		richer.AnnualIncome += 5_000
		indebted.MonthlyDebt += 100
		up, down := p.Decide(richer, r), p.Decide(a, indebted)

		for i, c := range base.Cards {
			rules := p.Cards[i]
			if c.PreApproved {
				if c.CreditLimit < rules.MinLimit || c.CreditLimit > rules.MaxLimit || c.CreditLimit%100 != 0 {
					t.Errorf("%s: limit %d outside the card's range", c.CardID, c.CreditLimit)
				}
				used := 12 * (10_000*(a.MonthlyHousing+r.MonthlyDebt) + p.NewCardPaymentBps*c.CreditLimit)
				if used > p.MaxDebtRatioBps*a.AnnualIncome {
					t.Errorf("%s: limit %d breaks the debt ratio", c.CardID, c.CreditLimit)
				}
			}
			if up.Cards[i].CreditLimit < c.CreditLimit {
				t.Errorf("%s: more income lowered the limit", c.CardID)
			}
			if down.Cards[i].CreditLimit > c.CreditLimit {
				t.Errorf("%s: more debt raised the limit", c.CardID)
			}

			// The income we suggest must be enough, and one dollar less must not be.
			need := p.IncomeFor(rules, a, r)
			at := a
			at.AnnualIncome = need
			if p.limit(rules, at, r) < rules.MinLimit {
				t.Errorf("%s: suggested income %d is not enough", c.CardID, need)
			}
			at.AnnualIncome = need - 1
			if p.limit(rules, at, r) >= rules.MinLimit {
				t.Errorf("%s: suggested income %d is higher than needed", c.CardID, need)
			}
		}
	})
}

func BenchmarkDecide(b *testing.B) {
	p := DefaultPolicy()
	for b.Loop() {
		p.Decide(good, goodReport)
	}
}
