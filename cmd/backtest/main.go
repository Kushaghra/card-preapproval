// Command backtest runs the card rules on real Lending Club borrowers and
// counts how many went on to default, by the best card the rules would have
// offered them.
//
//	go run ./cmd/backtest accepted_2007_to_2018Q4.csv.gz
package main

import (
	"compress/gzip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/credit"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./cmd/backtest accepted_2007_to_2018Q4.csv.gz")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		log.Fatal(err)
	}
	r, err := run(z, credit.DefaultPolicy())
	if err != nil {
		log.Fatal(err)
	}
	report := r.markdown()
	if err := os.WriteFile("results/backtest.md", []byte(report), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Print(report)
}

type loan struct {
	applicant credit.Applicant
	report    credit.Report
	year      int
	defaulted bool
}

// lastIssue is the newest month whose 3-year loans had time to finish before
// the data ends. Counting newer ones would favour people who repay early.
var lastIssue = time.Date(2015, time.December, 1, 0, 0, 0, 0, time.UTC)

var (
	errOutside  = errors.New("not a 3-year loan to one person, issued by December 2015")
	errOpen     = errors.New("not finished")
	errUnusable = errors.New("missing or unreadable values")
)

// parse turns one row into the inputs the rules need. The README lists where
// the data and the rules do not line up.
func parse(get func(string) string) (loan, error) {
	issued, err := time.Parse("Jan-2006", get("issue_d"))
	if err != nil || issued.After(lastIssue) || get("term") != "36 months" || get("application_type") != "Individual" {
		return loan{}, errOutside
	}
	var l loan
	switch status := get("loan_status"); {
	case strings.HasSuffix(status, "Fully Paid"):
	case strings.HasSuffix(status, "Charged Off"), status == "Default":
		l.defaulted = true
	default:
		return loan{}, errOpen
	}

	bad := false
	number := func(name string) float64 {
		v, err := strconv.ParseFloat(get(name), 64)
		if err != nil || v < 0 {
			bad = true
		}
		return v
	}
	income, dti := number("annual_inc"), number("dti")
	score, delinquencies, inquiries := number("fico_range_low"), number("delinq_2yrs"), number("inq_last_6mths")
	opened, err := time.Parse("Jan-2006", get("earliest_cr_line"))
	if err != nil || bad {
		return loan{}, errUnusable
	}

	// The data counts missed payments over two years and gives the months since
	// the last one. The rules look at one year.
	missed := 0
	if since, err := strconv.ParseFloat(get("mths_since_last_delinq"), 64); err == nil && since <= 12 {
		missed = int(delinquencies)
	}
	l.year = issued.Year()
	l.applicant = credit.Applicant{Age: 30, Province: "ON", AnnualIncome: int(income)}
	l.report = credit.Report{
		Score:           int(score),
		HistoryMonths:   (issued.Year()-opened.Year())*12 + int(issued.Month()-opened.Month()),
		MonthlyDebt:     int(math.Round(income * dti / 100 / 12)),
		MissedPayments:  missed,
		RecentInquiries: int(inquiries),
	}
	return l, nil
}

type tally struct{ loans, defaults int }

func (t *tally) add(defaulted bool) {
	t.loans++
	if defaulted {
		t.defaults++
	}
}

func (t tally) rate() float64 { return float64(t.defaults) / float64(max(t.loans, 1)) }

// interval is the 95% Wilson interval for the default rate.
func (t tally) interval() (float64, float64) {
	const z = 1.96
	n, p := float64(max(t.loans, 1)), t.rate()
	mid, half, div := p+z*z/(2*n), z*math.Sqrt(p*(1-p)/n+z*z/(4*n*n)), 1+z*z/n
	return (mid - half) / div, (mid + half) / div
}

const noCard = "No card"

type results struct {
	policy  credit.Policy
	skipped map[error]int
	all     tally
	best    map[string]*tally         // by best card offered
	byYear  map[int]map[string]*tally // the same, by year of issue
	byScore map[int]*tally
	failed  map[string]*tally // by rule of the first card that was not met
	labels  []string          // rules in the order they run
}

func run(in io.Reader, p credit.Policy) (*results, error) {
	rows := csv.NewReader(in)
	rows.ReuseRecord = true
	rows.FieldsPerRecord = -1 // the file has a few summary lines
	header, err := rows.Read()
	if err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	column := map[string]int{}
	for i, name := range header {
		column[name] = i
	}

	r := &results{policy: p, skipped: map[error]int{}, best: map[string]*tally{}, byYear: map[int]map[string]*tally{},
		byScore: map[int]*tally{}, failed: map[string]*tally{}}
	for {
		row, err := rows.Read()
		if err == io.EOF {
			return r, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read row: %w", err)
		}
		l, err := parse(func(name string) string {
			if i, ok := column[name]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		})
		if err != nil {
			r.skipped[err]++
			continue
		}
		r.add(l)
	}
}

func (r *results) add(l loan) {
	d := r.policy.Decide(l.applicant, l.report)
	best := noCard
	for _, c := range d.Cards { // best card first
		if c.PreApproved {
			best = c.Name
			break
		}
	}
	if r.byYear[l.year] == nil {
		r.byYear[l.year] = map[string]*tally{}
	}
	r.all.add(l.defaulted)
	count(r.best, best, l.defaulted)
	count(r.byYear[l.year], best, l.defaulted)
	count(r.byScore, l.report.Score, l.defaulted)

	if r.labels == nil {
		for _, ch := range d.Cards[0].Checks {
			r.labels = append(r.labels, ch.Label)
		}
	}
	for _, ch := range d.Cards[0].Checks {
		if !ch.Passed {
			count(r.failed, ch.Label, l.defaulted)
		}
	}
}

func count[K comparable](m map[K]*tally, k K, defaulted bool) {
	if m[k] == nil {
		m[k] = &tally{}
	}
	m[k].add(defaulted)
}

// scoreOnly is the default rate if the same number of people were chosen by
// highest score alone. People tied at the last score count in proportion.
func (r *results) scoreOnly(n int) float64 {
	scores := make([]int, 0, len(r.byScore))
	for s := range r.byScore {
		scores = append(scores, s)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(scores)))
	left, defaults := float64(n), 0.0
	for _, s := range scores {
		take := min(left, float64(r.byScore[s].loans))
		defaults += take * r.byScore[s].rate()
		left -= take
	}
	return defaults / float64(max(n, 1))
}

func (r *results) markdown() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	row := func(name string, t tally) {
		lo, hi := t.interval()
		line("| %s | %s | %.1f%% | %.1f%% | %.1f%% to %.1f%% |", name, commas(t.loans),
			100*float64(t.loans)/float64(max(r.all.loans, 1)), 100*t.rate(), 100*lo, 100*hi)
	}
	names := make([]string, 0, len(r.policy.Cards)+1)
	for _, c := range r.policy.Cards {
		names = append(names, c.Name)
	}
	names = append(names, noCard)

	line("# Card rules on real borrowers\n")
	line("Rule set %s, unchanged, on %s finished 3-year Lending Club loans issued from 2007 to 2015. %.1f%% defaulted.\n",
		r.policy.Version, commas(r.all.loans), 100*r.all.rate())
	line("## By the best card the rules would offer\n")
	line("| Best card | Borrowers | Share | Defaulted | 95%% interval |\n|---|---|---|---|---|")
	for _, n := range names {
		if t := r.best[n]; t != nil {
			row(n, *t)
		}
	}
	if t := r.best[names[0]]; t != nil {
		line("\nPicking the same %s people by highest score alone: %.1f%% defaulted.", commas(t.loans), 100*r.scoreOnly(t.loans))
	}

	line("\n## By rule missed for %s\n", names[0])
	line("One person can miss several rules.\n")
	line("| Rule missed | Borrowers | Share | Defaulted | 95%% interval |\n|---|---|---|---|---|")
	for _, l := range r.labels {
		if t := r.failed[l]; t != nil {
			row(l, *t)
		}
	}

	line("\n## By year of the loan\n")
	line("Share who defaulted.\n")
	line("| Year | %s |\n|---%s|", strings.Join(names, " | "), strings.Repeat("|---", len(names)))
	years := make([]int, 0, len(r.byYear))
	for y := range r.byYear {
		years = append(years, y)
	}
	sort.Ints(years)
	for _, y := range years {
		cells := make([]string, len(names))
		for i, n := range names {
			cells[i] = "too few"
			if t := r.byYear[y][n]; t != nil && t.loans >= 100 {
				cells[i] = fmt.Sprintf("%.1f%%", 100*t.rate())
			}
		}
		line("| %d | %s |", y, strings.Join(cells, " | "))
	}

	line("\n## Rows left out\n")
	for _, why := range []error{errOutside, errOpen, errUnusable} {
		line("- %s: %s", commas(r.skipped[why]), why)
	}
	return b.String()
}

func commas(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
