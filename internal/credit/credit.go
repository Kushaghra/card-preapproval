// Package credit decides which cards an applicant is pre-approved for.
//
// It is a pure function of the applicant, their credit report and a versioned
// policy: no clock, network or storage. That keeps every decision repeatable
// from its saved inputs. All money is whole dollars and all rates are basis
// points, so there is no floating-point rounding in a decision.
package credit

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
)

// Applicant is what the person tells us.
type Applicant struct {
	Age            int    `json:"age" dynamodbav:"age"`
	Province       string `json:"province" dynamodbav:"province"`
	AnnualIncome   int    `json:"annualIncome" dynamodbav:"annualIncome"`
	MonthlyHousing int    `json:"monthlyHousing" dynamodbav:"monthlyHousing"`
}

// Report is what the credit bureau tells us. Score is 0 when there is none.
type Report struct {
	Score            int  `json:"score" dynamodbav:"score"`
	HistoryMonths    int  `json:"historyMonths" dynamodbav:"historyMonths"`
	MonthlyDebt      int  `json:"monthlyDebt" dynamodbav:"monthlyDebt"`
	MissedPayments   int  `json:"missedPayments" dynamodbav:"missedPayments"`
	RecentInquiries  int  `json:"recentInquiries" dynamodbav:"recentInquiries"`
	ActiveBankruptcy bool `json:"activeBankruptcy" dynamodbav:"activeBankruptcy"`
}

// Card is one product and the rules for getting it.
type Card struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Summary            string `json:"summary"`
	AnnualFee          int    `json:"annualFee"`
	InterestRateBps    int    `json:"interestRateBps"`
	Deposit            int    `json:"deposit"`
	MinScore           int    `json:"minScore"` // 0 means a score is not needed
	MinIncome          int    `json:"minIncome"`
	MinHistoryMonths   int    `json:"minHistoryMonths"`
	MaxMissedPayments  int    `json:"maxMissedPayments"`
	MaxRecentInquiries int    `json:"maxRecentInquiries"`
	MinLimit           int    `json:"minLimit"`
	MaxLimit           int    `json:"maxLimit"`
	IncomeShareBps     int    `json:"incomeShareBps"` // limit cap as a share of yearly income
}

// Policy is the full set of rules. Version is saved with every decision.
type Policy struct {
	Version           string `json:"version"`
	MaxDebtRatioBps   int    `json:"maxDebtRatioBps"`
	NewCardPaymentBps int    `json:"newCardPaymentBps"` // share of the new limit counted as a monthly payment
	OfferValidDays    int    `json:"offerValidDays"`
	Cards             []Card `json:"cards"`
}

// Check is one rule applied to one card.
type Check struct {
	Code    string `json:"code" dynamodbav:"code"`
	Label   string `json:"label" dynamodbav:"label"`
	Passed  bool   `json:"passed" dynamodbav:"passed"`
	Actual  string `json:"actual" dynamodbav:"actual"`
	Needed  string `json:"needed" dynamodbav:"needed"`
	Message string `json:"message,omitempty" dynamodbav:"message,omitempty"` // only when it failed
}

// CardDecision is the outcome for one card.
type CardDecision struct {
	CardID          string  `json:"cardId" dynamodbav:"cardId"`
	Name            string  `json:"name" dynamodbav:"name"`
	Summary         string  `json:"summary" dynamodbav:"summary"`
	AnnualFee       int     `json:"annualFee" dynamodbav:"annualFee"`
	InterestRateBps int     `json:"interestRateBps" dynamodbav:"interestRateBps"`
	Deposit         int     `json:"deposit" dynamodbav:"deposit"`
	PreApproved     bool    `json:"preApproved" dynamodbav:"preApproved"`
	CreditLimit     int     `json:"creditLimit,omitempty" dynamodbav:"creditLimit,omitempty"`
	Checks          []Check `json:"checks" dynamodbav:"checks"`
}

// Decision is the outcome for every card, in policy order.
type Decision struct {
	PolicyVersion string         `json:"policyVersion" dynamodbav:"policyVersion"`
	Cards         []CardDecision `json:"cards" dynamodbav:"cards"`
}

// AgeOfMajority is the youngest age at which a person can sign a credit
// agreement, by province or territory.
var AgeOfMajority = map[string]int{
	"AB": 18, "MB": 18, "ON": 18, "PE": 18, "QC": 18, "SK": 18,
	"BC": 19, "NB": 19, "NL": 19, "NS": 19, "NT": 19, "NU": 19, "YT": 19,
}

//go:embed policy.json
var policyJSON []byte

// DefaultPolicy returns the policy built into the program.
func DefaultPolicy() Policy {
	var p Policy
	if err := json.Unmarshal(policyJSON, &p); err != nil {
		panic("credit: built-in policy is invalid: " + err.Error())
	}
	return p
}

// Decide applies the policy. Every rule runs even after one fails, so the
// applicant sees all the reasons at once.
func (p Policy) Decide(a Applicant, r Report) Decision {
	d := Decision{PolicyVersion: p.Version, Cards: make([]CardDecision, 0, len(p.Cards))}
	for _, c := range p.Cards {
		d.Cards = append(d.Cards, p.decideCard(c, a, r))
	}
	return d
}

func (p Policy) decideCard(c Card, a Applicant, r Report) CardDecision {
	limit := p.limit(c, a, r)
	needAge := AgeOfMajority[a.Province]

	checks := []Check{
		check("AGE", "Age", a.Age >= needAge && needAge > 0,
			strconv.Itoa(a.Age), fmt.Sprintf("%d or older", needAge),
			fmt.Sprintf("You must be at least %d to hold a credit card in your province or territory.", needAge)),
		check("BANKRUPTCY", "Bankruptcy", !r.ActiveBankruptcy,
			yesNo(r.ActiveBankruptcy, "Active", "None active"), "None active",
			"There is an active bankruptcy on your credit report."),
		check("INCOME", "Yearly income", a.AnnualIncome >= c.MinIncome,
			dollars(a.AnnualIncome), dollars(c.MinIncome)+" or more",
			fmt.Sprintf("This card needs a yearly income of at least %s.", dollars(c.MinIncome))),
	}

	if c.MinScore > 0 {
		msg := fmt.Sprintf("Your credit score is %d. This card needs %d or higher.", r.Score, c.MinScore)
		if r.Score == 0 {
			msg = "You do not have a credit score yet, and this card needs one."
		}
		checks = append(checks, check("SCORE", "Credit score", r.Score >= c.MinScore,
			yesNo(r.Score == 0, "None", strconv.Itoa(r.Score)), fmt.Sprintf("%d or higher", c.MinScore), msg))
	}
	if c.MinHistoryMonths > 0 {
		checks = append(checks, check("HISTORY", "Credit history", r.HistoryMonths >= c.MinHistoryMonths,
			months(r.HistoryMonths), months(c.MinHistoryMonths)+" or more",
			fmt.Sprintf("Your credit history covers %s. This card needs %s.", months(r.HistoryMonths), months(c.MinHistoryMonths))))
	}
	checks = append(checks,
		check("MISSED_PAYMENTS", "Missed payments, last 12 months", r.MissedPayments <= c.MaxMissedPayments,
			strconv.Itoa(r.MissedPayments), atMost(c.MaxMissedPayments),
			fmt.Sprintf("Missed payments in the last 12 months: %d. This card allows %d.", r.MissedPayments, c.MaxMissedPayments)),
		check("INQUIRIES", "Credit applications, last 6 months", r.RecentInquiries <= c.MaxRecentInquiries,
			strconv.Itoa(r.RecentInquiries), atMost(c.MaxRecentInquiries),
			fmt.Sprintf("Credit applications in the last 6 months: %d. This card allows %d.", r.RecentInquiries, c.MaxRecentInquiries)),
		p.affordability(c, a, r, limit),
	)

	d := CardDecision{
		CardID: c.ID, Name: c.Name, Summary: c.Summary, AnnualFee: c.AnnualFee,
		InterestRateBps: c.InterestRateBps, Deposit: c.Deposit, PreApproved: true, Checks: checks,
	}
	for _, ch := range checks {
		if !ch.Passed {
			d.PreApproved = false
		}
	}
	if d.PreApproved {
		d.CreditLimit = limit
	}
	return d
}

// limit is the largest multiple of $100 that stays within the card's maximum,
// its share of income, and the debt ratio. It can be below the card's minimum.
func (p Policy) limit(c Card, a Applicant, r Report) int {
	byIncome := a.AnnualIncome * c.IncomeShareBps / 10_000

	// The debt ratio allows housing + debt + payment share * limit <= ratio * income / 12.
	// Multiplying through by 12 * 10,000 keeps this in whole numbers.
	room := a.AnnualIncome*p.MaxDebtRatioBps - 12*10_000*(a.MonthlyHousing+r.MonthlyDebt)
	byDebt := 0
	if room > 0 {
		byDebt = room / (12 * p.NewCardPaymentBps)
	}
	return min(c.MaxLimit, byIncome, byDebt) / 100 * 100
}

// IncomeFor is the lowest yearly income at which the card's smallest limit is
// affordable, with housing and debt unchanged. The card's minimum income is a
// separate rule and can be higher.
func (p Policy) IncomeFor(c Card, a Applicant, r Report) int {
	byShare := ceilDiv(c.MinLimit*10_000, c.IncomeShareBps)
	byDebt := ceilDiv(12*(10_000*(a.MonthlyHousing+r.MonthlyDebt)+p.NewCardPaymentBps*c.MinLimit), p.MaxDebtRatioBps)
	return max(byShare, byDebt)
}

func (p Policy) affordability(c Card, a Applicant, r Report, limit int) Check {
	// What monthly costs would be with the smallest limit this card offers.
	monthly := a.MonthlyHousing + r.MonthlyDebt + ceilDiv(c.MinLimit*p.NewCardPaymentBps, 10_000)
	actual := "No income"
	if a.AnnualIncome > 0 {
		actual = percent(ceilDiv(monthly*12*100, a.AnnualIncome)) + " of income"
	}
	return check("AFFORDABILITY", "Housing and debt payments", limit >= c.MinLimit,
		actual, "About "+percent(p.MaxDebtRatioBps/100)+" or less",
		fmt.Sprintf("Housing and debt payments would take up too much of your income. With the same payments, you would need a yearly income of at least %s.",
			dollars(max(p.IncomeFor(c, a, r), c.MinIncome))))
}

func check(code, label string, ok bool, actual, needed, msg string) Check {
	c := Check{Code: code, Label: label, Passed: ok, Actual: actual, Needed: needed}
	if !ok {
		c.Message = msg
	}
	return c
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

func yesNo(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

func atMost(n int) string {
	if n == 0 {
		return "None"
	}
	return fmt.Sprintf("%d or fewer", n)
}

func months(n int) string {
	if n == 1 {
		return "1 month"
	}
	return fmt.Sprintf("%d months", n)
}

func percent(n int) string { return strconv.Itoa(n) + "%" }

func dollars(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return "$" + s
}
