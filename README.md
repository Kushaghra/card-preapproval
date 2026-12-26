# Card pre-approval

**Live demo: https://d2n8xwunmzkk70.cloudfront.net**

A web app that tells a person which credit cards they are pre-approved for, at what limit, and why. The front end is
React and TypeScript. The service is Go. On AWS it runs on Lambda, API Gateway, DynamoDB, S3 and CloudFront.

**This is a demo.** The bank, the cards, the rules and the people in the app are made up. It never asks for a name or any
other personal detail, and no real credit bureau is involved. The rules were also [tested on 620,754 real
loans](#tested-on-real-borrowers).

![A result: two cards offered, one refused with the reasons](docs/result.png)

## What it does

1. You pick a test person. Each one has a made-up credit file: a long clean history, no score yet, missed payments, an
   active bankruptcy and so on. One makes the credit bureau fail, to show what happens then.
2. You can change their income, housing cost, age and province.
3. The service applies written rules to each card and returns an offer or every reason for a refusal. When payments are
   too high for the income, it says what income would be enough.
4. You can apply for one of the offered cards. Offers last 30 days.

## How it is built

```
Browser ──> CloudFront ──┬──> S3                      the React site
                         └──> API Gateway ──> Lambda  the Go service ──> DynamoDB
```

| Folder | What is in it |
|---|---|
| `internal/credit` | The decision rules. No network, clock or storage, so the same input always gives the same answer |
| `internal/bureau` | The made-up credit files |
| `internal/store` | Saving checks, in DynamoDB or in memory |
| `internal/app` | One check from start to finish, retries, expiry and applying |
| `internal/api` | The HTTP routes, validation and error messages |
| `cmd/backtest` | The test on real loans |
| `web` | The React site |
| `infra` | The AWS resources, in CloudFormation |
| `scripts/aws.mjs` | Deploy, release, measure and delete |

Decisions worth knowing about:

- **Retries are safe.** The browser sends an `Idempotency-Key` with each check. If a reply is lost and the person tries
  again, they get the first result, not a second check. The key and the check are saved in one DynamoDB transaction.
- **One application per check.** Applying is a conditional write, so two clicks or two tabs cannot both succeed.
- **Every decision can be explained later.** The answers, the credit file, each rule's result and the version of the
  rules are saved together.
- **No rounding surprises.** Money is whole dollars and rates are whole basis points. There are no decimals in a decision.
- **Age and province only decide whether someone is old enough to sign.** A test checks that they change nothing else.
- **Logs hold no answers and no result addresses**, because anyone with a result's address can open it.

## Run it on your computer

You need [Go](https://go.dev/dl/) and [Node](https://nodejs.org/) 22 or newer. No AWS account is needed.

```
npm --prefix web ci
npm --prefix web run build
go run ./cmd/server
```

Open http://localhost:8080. Checks are kept in memory until you stop it.

## Tested on real borrowers

Do the rules tell safer borrowers from riskier ones? I ran the same Go code, with the rules unchanged, on 620,754 real
loans from [Lending Club](https://www.kaggle.com/datasets/wordsforthewise/lending-club), a US lender that published
what happened to each loan.

| Best card the rules would offer | Borrowers | Defaulted on their loan |
|---|---|---|
| Alder Travel | 72,022 | 5.7% |
| Alder Everyday | 514,266 | 14.8% |
| Alder Secured | 33,561 | 17.9% |
| No card | 905 | 18.9% |

The order is right, and Travel came out lowest in every year with enough loans to tell. Most of that comes from the credit score. Picking the same number of people
by highest score alone gives 6.1%, so the other Travel rules add only a little. [Full results](results/backtest.md).

What this does not show:

- These are US personal loans, not Canadian credit cards.
- Lending Club had already turned down weaker applicants. Nobody here scores below 610, so the lower cards are hardly
  tested.
- The data has no age, housing cost or active bankruptcy. Those rules were not tested, and leaving out housing makes the
  payment rule too easy to pass.
- Missed payments are counted over two years in the data. They are used only if the latest was within 12 months.
- Only 3-year loans issued by December 2015 are used, so that all of them had time to finish.

To repeat it, download `accepted_2007_to_2018Q4.csv.gz` (375 MB) from that Kaggle page and run:

```
go run ./cmd/backtest accepted_2007_to_2018Q4.csv.gz
```

## Tests

```
go test ./...
npm --prefix web test
npm --prefix web run e2e
```

- **Go tests** cover each rule at its limit, every province's legal age, bad requests, expiry, and 50 copies of the same
  request arriving at once. A fuzz test looks for incomes and debts that break rules such as "earning more never lowers
  your limit".
- **Storage tests** run twice, on memory and on DynamoDB Local. The second needs
  `docker run -p 8000:8000 amazon/dynamodb-local` and `DYNAMODB_TEST_ENDPOINT=http://localhost:8000`. Without them it is
  skipped. CI always runs it.
- **Jest** tests the React components. **Playwright** drives the whole app at desktop and phone sizes and scans for
  accessibility problems. It needs `npx playwright install chromium` once, from the `web` folder.

## Put it on AWS

You also need the [AWS CLI](https://aws.amazon.com/cli/), version 2.32 or newer, and an AWS account.

```
aws login --region us-east-2
node scripts/aws.mjs deploy
```

It uses the Ohio region, `us-east-2`. For another one, set `AWS_REGION` first and change it in `.github/workflows/ci.yml`.

The first run takes about 5 minutes and ends with the app's address. Then:

| Command | What it does |
|---|---|
| `node scripts/aws.mjs measure` | Times 200 checks on the live app |
| `node scripts/aws.mjs connect-github Kushaghra/card-preapproval` | Lets GitHub release each push to `main` that passes the tests, with no AWS key stored in GitHub |
| `node scripts/aws.mjs destroy` | Deletes everything, so nothing can be charged |

GitHub can only replace the code and the site. A change in `infra` still needs `deploy` from your computer.

## Limits

- The rules are simple and invented. A real lender's are far more detailed and are checked for fairness.
- There are no accounts. Anyone with a result's address can open it until it expires.
- An application is only recorded. Nothing happens to it afterwards.
- The API is limited to about 20 requests a second, to keep a public demo cheap.
