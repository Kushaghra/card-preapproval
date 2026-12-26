// Runs the app on AWS. Needs Go, Node and the AWS CLI.
//
//   node scripts/aws.mjs deploy                 create or update everything
//   node scripts/aws.mjs release                update only the code and the site
//   node scripts/aws.mjs measure                time 200 checks on the live app
//   node scripts/aws.mjs connect-github o/repo  let GitHub Actions run "release"
//   node scripts/aws.mjs destroy                delete everything
import { execFileSync, execSync } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { mkdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

process.chdir(join(dirname(fileURLToPath(import.meta.url)), ".."));

const region = process.env.AWS_REGION ?? "ca-central-1";
const stack = process.env.STACK_NAME ?? "card-preapproval";
const githubStack = `${stack}-github`;
const zip = "build/lambda.zip";
const env = { ...process.env, AWS_REGION: region, AWS_DEFAULT_REGION: region, AWS_PAGER: "" };

const step = (text) => console.log(`\n> ${text}`);
const run = (command, extra = {}) => execSync(command, { stdio: "inherit", env: { ...env, ...extra } });
const aws = (...args) => execFileSync("aws", args, { env, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"], maxBuffer: 1 << 28 });
const awsJson = (...args) => JSON.parse(aws(...args, "--output", "json"));
const awsShow = (...args) => execFileSync("aws", args, { env, stdio: "inherit" });

function outputs(name = stack) {
  const found = awsJson("cloudformation", "describe-stacks", "--stack-name", name).Stacks[0];
  return Object.fromEntries(found.Outputs.map((o) => [o.OutputKey, o.OutputValue]));
}

function build() {
  step("Building the Lambda program and the site");
  mkdirSync("build", { recursive: true });
  run("go build -trimpath -tags lambda.norpc -ldflags=-s -o build/bootstrap ./cmd/lambda", {
    GOOS: "linux",
    GOARCH: "arm64",
    CGO_ENABLED: "0",
  });
  run(`go run ./cmd/package build/bootstrap ${zip}`);
  run("npm --prefix web ci --no-audit --no-fund");
  run("npm --prefix web run build");
}

const codeBucket = () => `${stack}-code-${awsJson("sts", "get-caller-identity").Account}-${region}`;

function deployStack() {
  const bucket = codeBucket();
  const buckets = awsJson("s3api", "list-buckets").Buckets.map((b) => b.Name);
  if (!buckets.includes(bucket)) {
    step(`Creating the bucket ${bucket}`);
    awsShow("s3", "mb", `s3://${bucket}`);
  }
  const key = `${createHash("sha256").update(readFileSync(zip)).digest("hex")}.zip`;
  awsShow("s3", "cp", zip, `s3://${bucket}/${key}`, "--no-progress");

  step("Creating or updating the AWS resources. The first time takes about 5 minutes.");
  awsShow(
    "cloudformation", "deploy", "--stack-name", stack, "--template-file", "infra/template.yaml",
    "--capabilities", "CAPABILITY_IAM", "--no-fail-on-empty-changeset",
    "--parameter-overrides", `CodeBucket=${bucket}`, `CodeKey=${key}`,
  );
}

async function release() {
  const out = outputs();
  step("Releasing the API");
  aws("lambda", "update-function-code", "--function-name", out.FunctionName, "--zip-file", `fileb://${zip}`);
  awsShow("lambda", "wait", "function-updated", "--function-name", out.FunctionName);

  step("Releasing the site");
  // Files in assets have a hash in their name, so browsers can keep them. The
  // page goes last, so it never points at a file that is not there yet.
  const web = `s3://${out.WebBucketName}`;
  awsShow("s3", "cp", "web/dist/assets", `${web}/assets`, "--recursive", "--no-progress",
    "--cache-control", "public,max-age=31536000,immutable");
  awsShow("s3", "cp", "web/dist", web, "--recursive", "--no-progress",
    "--exclude", "assets/*", "--cache-control", "no-cache");
  aws("cloudfront", "create-invalidation", "--distribution-id", out.DistributionId, "--paths", "/", "/index.html", "/icon.svg");

  await smokeTest(out.Url);
  console.log(`\nLive at ${out.Url}`);
}

const maya = { personId: "maya", age: 34, province: "ON", annualIncome: 92000, monthlyHousing: 1850 };

async function newCheck(url, key = randomUUID()) {
  const response = await fetch(`${url}/api/pre-approvals`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "Idempotency-Key": key },
    body: JSON.stringify(maya),
  });
  if (response.status !== 201) throw new Error(`the API answered ${response.status}: ${await response.text()}`);
  return response.json();
}

async function smokeTest(url) {
  step("Checking the live app");
  const page = await fetch(url);
  if (!page.ok || !(await page.text()).includes('id="root"')) throw new Error(`the site answered ${page.status}`);
  const key = randomUUID();
  const first = await newCheck(url, key);
  const retry = await newCheck(url, key);
  if (first.id !== retry.id) throw new Error("a retry made a second check");
  const saved = await (await fetch(`${url}/api/pre-approvals/${first.id}`)).json();
  if (saved.id !== first.id) throw new Error("the saved check could not be read back");
  console.log("The page loads, a check is saved and read back, and a retry is not counted twice.");
}

function summary(name, times) {
  const sorted = times.toSorted((a, b) => a - b);
  const at = (p) => `${sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * p) - 1)].toFixed(1)} ms`;
  console.log(`${name}: median ${at(0.5)}, 95th percentile ${at(0.95)}, slowest ${at(1)} (${sorted.length} checks)`);
}

async function measure() {
  const { Url: url, LogGroupName: logs } = outputs();
  const count = 200;
  step(`Timing ${count} checks, one after another`);
  const since = Date.now();
  await newCheck(url); // wakes the function up; not counted below
  const times = [];
  for (let i = 0; i < count; i++) {
    const start = performance.now();
    await newCheck(url);
    times.push(performance.now() - start);
  }
  step("Waiting for the logs");
  await new Promise((resolve) => setTimeout(resolve, 15_000));
  const events = awsJson("logs", "filter-log-events", "--log-group-name", logs, "--start-time", String(since),
    "--filter-pattern", '{ $.route = "POST /api/pre-approvals" }').events;
  const inside = events.map((e) => JSON.parse(e.message).ms).slice(1);
  summary("From this computer, network included", times);
  if (inside.length > 0) summary("Inside Lambda, DynamoDB included", inside);
}

async function connectGitHub(repo) {
  if (!/^[\w.-]+\/[\w.-]+$/.test(repo ?? "")) throw new Error("say which repository, such as Kushaghra/card-preapproval");
  const response = await fetch(`https://api.github.com/repos/${repo}`);
  if (!response.ok) throw new Error(`GitHub answered ${response.status} for ${repo}. The repository must be public.`);
  const { id, name, owner } = await response.json();
  // Repositories created after July 15, 2026 have IDs in their token's subject.
  const subject = `repo:${owner.login}@${owner.id}/${name}@${id}:ref:refs/heads/main`;

  const out = outputs();
  const providers = awsJson("iam", "list-open-id-connect-providers").OpenIDConnectProviderList;
  const stacks = awsJson("cloudformation", "list-stacks", "--stack-status-filter", "CREATE_COMPLETE", "UPDATE_COMPLETE").StackSummaries;
  // Keep managing the provider if this stack made it.
  const ours = stacks.some((s) => s.StackName === githubStack) &&
    awsJson("cloudformation", "describe-stack-resources", "--stack-name", githubStack).StackResources
      .some((r) => r.LogicalResourceId === "Provider");
  const exists = providers.some((p) => p.Arn.endsWith("/token.actions.githubusercontent.com"));

  step(`Letting ${repo} release new versions`);
  awsShow(
    "cloudformation", "deploy", "--stack-name", githubStack, "--template-file", "infra/github-role.yaml",
    "--capabilities", "CAPABILITY_IAM", "--no-fail-on-empty-changeset", "--parameter-overrides",
    `Subject=${subject}`, `FunctionArn=${out.FunctionArn}`, `WebBucketName=${out.WebBucketName}`,
    `DistributionId=${out.DistributionId}`, `AppStackName=${stack}`, `CreateProvider=${ours || !exists ? "yes" : "no"}`,
  );
  console.log(`\nLast step: open https://github.com/${repo}/settings/variables/actions/new and add`);
  console.log(`  Name:  AWS_ROLE_ARN\n  Value: ${outputs(githubStack).RoleArn}`);
}

function destroy() {
  step("Deleting everything this project made on AWS");
  const names = awsJson("cloudformation", "describe-stacks").Stacks.map((s) => s.StackName);
  if (names.includes(githubStack)) {
    aws("cloudformation", "delete-stack", "--stack-name", githubStack);
    awsShow("cloudformation", "wait", "stack-delete-complete", "--stack-name", githubStack);
  }
  if (names.includes(stack)) {
    awsShow("s3", "rm", `s3://${outputs().WebBucketName}`, "--recursive", "--only-show-errors");
    aws("cloudformation", "delete-stack", "--stack-name", stack);
    awsShow("cloudformation", "wait", "stack-delete-complete", "--stack-name", stack);
  }
  const bucket = codeBucket();
  if (awsJson("s3api", "list-buckets").Buckets.some((b) => b.Name === bucket)) {
    awsShow("s3", "rb", `s3://${bucket}`, "--force");
  }
  console.log("\nDone.");
}

const [command, argument] = process.argv.slice(2);
const commands = {
  deploy: async () => { build(); deployStack(); await release(); },
  release: async () => { build(); await release(); },
  measure,
  "connect-github": () => connectGitHub(argument),
  destroy,
};
try {
  if (!commands[command]) throw new Error(`choose one of: ${Object.keys(commands).join(", ")}`);
  await commands[command]();
} catch (error) {
  // A failed program has already printed its own message.
  console.error(`\nStopped: ${error.message}`);
  process.exitCode = 1;
}
