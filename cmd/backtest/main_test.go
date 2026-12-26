package main

import (
	"math"
	"strings"
	"testing"

	"github.com/Kushaghra/card-preapproval/internal/credit"
)

// These rows are made up, in the layout of the real file.
const sample = `id,term,application_type,issue_d,loan_status,annual_inc,dti,fico_range_low,delinq_2yrs,mths_since_last_delinq,inq_last_6mths,earliest_cr_line
1, 36 months,Individual,Dec-2015,Fully Paid,90000,12.0,760,0,,1,Jan-2005
2, 36 months,Individual,Mar-2014,Charged Off,40000,20.0,670,1,30,2,Mar-2010
3, 36 months,Individual,Mar-2014,Charged Off,40000,20.0,670,2,5,2,Mar-2010
4, 36 months,Individual,Mar-2014,Does not meet the credit policy. Status:Fully Paid,4000,20.0,670,0,,2,Mar-2010
5, 36 months,Individual,Jan-2016,Fully Paid,90000,12.0,760,0,,1,Jan-2005
6, 60 months,Individual,Mar-2014,Fully Paid,90000,12.0,760,0,,1,Jan-2005
7, 36 months,Joint App,Mar-2014,Fully Paid,90000,12.0,760,0,,1,Jan-2005
8, 36 months,Individual,Dec-2015,Late (31-120 days),90000,12.0,760,0,,1,Jan-2005
9, 36 months,Individual,Dec-2015,Fully Paid,90000,,760,0,,1,Jan-2005
Total amount funded: 1
`

func TestRun(t *testing.T) {
	r, err := run(strings.NewReader(sample), credit.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]tally{
		"Alder Travel":   {1, 0},
		"Alder Everyday": {1, 1}, // the missed payment was 30 months ago
		"Alder Secured":  {1, 1}, // two missed payments, 5 months ago
		noCard:           {1, 0},
	}
	for name, w := range want {
		if got := r.best[name]; got == nil || *got != w {
			t.Errorf("%s: %v, want %v", name, got, w)
		}
	}
	if r.all != (tally{4, 2}) {
		t.Errorf("all: %v", r.all)
	}
	for why, n := range map[error]int{errOutside: 4, errOpen: 1, errUnusable: 1} {
		if r.skipped[why] != n {
			t.Errorf("%v: %d, want %d", why, r.skipped[why], n)
		}
	}
	// Top two by score: the 760 (repaid), then one of three at 670, two of whom defaulted.
	if got := r.scoreOnly(2); math.Abs(got-1.0/3) > 1e-9 {
		t.Errorf("score only: %v, want 1/3", got)
	}
}

func TestInterval(t *testing.T) {
	lo, hi := tally{100, 10}.interval()
	if math.Abs(lo-0.0552) > 0.0001 || math.Abs(hi-0.1744) > 0.0001 {
		t.Errorf("got %.4f to %.4f", lo, hi)
	}
}
