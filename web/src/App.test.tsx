import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { App } from "./App";
import type { Person, PreApproval } from "./api";

const people: Person[] = [
  { id: "maya", name: "Maya", about: "Long history", defaults: { age: 34, province: "ON", annualIncome: 92000, monthlyHousing: 1850 } },
  { id: "priya", name: "Priya", about: "No score", defaults: { age: 29, province: "AB", annualIncome: 68000, monthlyHousing: 1500 } },
];

const result: PreApproval = {
  id: "ABC123",
  createdAt: "2026-12-26T15:00:00Z",
  expiresAt: "2027-01-25T15:00:00Z",
  personId: "maya",
  applicant: people[0]!.defaults,
  policyVersion: "test-1",
  application: null,
  cards: [
    { cardId: "travel", name: "Alder Travel", summary: "Points", annualFee: 120, interestRateBps: 2099, deposit: 0, preApproved: true, creditLimit: 18400,
      checks: [{ code: "SCORE", label: "Credit score", passed: true, actual: "768", needed: "720 or higher" }] },
    { cardId: "everyday", name: "Alder Everyday", summary: "Cash back", annualFee: 0, interestRateBps: 2199, deposit: 0, preApproved: false,
      checks: [{ code: "SCORE", label: "Credit score", passed: false, actual: "600", needed: "650 or higher", message: "Your credit score is 600." }] },
  ],
};

type Reply = { status?: number; body: unknown } | "offline";

/** Answers fetch calls in order for each route and records what was sent. */
function serve(routes: Record<string, Reply[]>) {
  const sent: { route: string; key: string | null; body: unknown }[] = [];
  globalThis.fetch = jest.fn(async (url: string, init: RequestInit = {}) => {
    const route = `${init.method ?? "GET"} ${url}`;
    sent.push({
      route,
      key: (init.headers as Record<string, string> | undefined)?.["Idempotency-Key"] ?? null,
      body: init.body ? JSON.parse(init.body as string) : null,
    });
    const reply = routes[route]?.shift();
    if (!reply) throw new Error(`unexpected ${route}`);
    if (reply === "offline") throw new TypeError("Failed to fetch");
    const status = reply.status ?? 200;
    return { ok: status < 400, status, json: async () => reply.body } as Response;
  }) as unknown as typeof fetch;
  return sent;
}

const POST = "POST /api/pre-approvals";
const button = (name: RegExp | string) => screen.findByRole("button", { name });

let nextKey = 0;
beforeEach(() => {
  window.location.hash = "";
  Object.defineProperty(globalThis.crypto, "randomUUID", { configurable: true, value: () => `key-${++nextKey}` });
});

test("checks, shows offers and reasons, then applies", async () => {
  const application = { reference: "APP-1", cardId: "travel", creditLimit: 18400, createdAt: "2026-12-26T15:01:00Z" };
  const sent = serve({
    "GET /api/test-people": [{ body: people }],
    [POST]: [{ status: 201, body: result }],
    "POST /api/pre-approvals/ABC123/application": [{ status: 201, body: application }],
  });
  render(<App />);
  await userEvent.click(await button("Check my cards"));

  expect(await screen.findByRole("heading", { level: 1 })).toHaveTextContent("Maya is pre-approved for 1 card");
  expect(sent[1]?.body).toEqual({ personId: "maya", age: 34, province: "ON", annualIncome: 92000, monthlyHousing: 1850 });
  expect(screen.getByText("Your credit score is 600.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Apply for Alder Everyday/ })).not.toBeInTheDocument();
  expect(window.location.hash).toBe("#/check/ABC123");

  await userEvent.click(await button("Apply for Alder Travel"));
  const status = await screen.findByRole("status");
  expect(status).toHaveTextContent("APP-1");
  expect(status).toHaveFocus();
  expect(screen.queryByRole("button", { name: /Apply for/ })).not.toBeInTheDocument();
});

test("trying again reuses the key, and changing an answer makes a new one", async () => {
  const sent = serve({
    "GET /api/test-people": [{ body: people }],
    [POST]: ["offline", "offline", { status: 201, body: result }],
  });
  render(<App />);
  await userEvent.click(await button("Check my cards"));
  expect(await screen.findByRole("alert")).toHaveTextContent("could not reach the server");
  await userEvent.click(await button("Check my cards"));
  await waitFor(() => expect(sent.filter((s) => s.route === POST)).toHaveLength(2));
  await button("Check my cards");
  await userEvent.type(screen.getByLabelText("Age"), "{Backspace}5");
  await userEvent.click(await button("Check my cards"));
  await screen.findByRole("heading", { name: /pre-approved for 1 card/ });

  const keys = sent.filter((s) => s.route === POST).map((s) => s.key);
  expect(keys[1]).toBe(keys[0]);
  expect(keys[2]).not.toBe(keys[0]);
});

test("a bad answer is explained, focused and not sent", async () => {
  const sent = serve({ "GET /api/test-people": [{ body: people }] });
  render(<App />);
  const income = await screen.findByLabelText("Yearly income");
  await userEvent.clear(income);
  await userEvent.type(income, "lots");
  await userEvent.click(await button("Check my cards"));
  expect(income).toHaveFocus();
  expect(income).toHaveAccessibleDescription(/Enter a yearly income/);
  expect(sent).toHaveLength(1);
});

test("choosing a person fills in their details", async () => {
  serve({ "GET /api/test-people": [{ body: people }] });
  render(<App />);
  await userEvent.click(await screen.findByRole("radio", { name: /Priya/ }));
  expect(screen.getByLabelText("Yearly income")).toHaveValue("68,000");
  expect(screen.getByLabelText("Province or territory")).toHaveValue("AB");
});

test("opening a saved result by its address", async () => {
  window.location.hash = "/check/ABC123";
  serve({ "GET /api/test-people": [{ body: people }], "GET /api/pre-approvals/ABC123": [{ body: result }] });
  render(<App />);
  const table = within(await screen.findByText("Alder Everyday").then((e) => e.closest("li")!));
  expect(table.getByText("Not met")).toBeInTheDocument();
});

test("an expired result goes back to the form with the reason", async () => {
  window.location.hash = "/check/OLD";
  serve({
    "GET /api/test-people": [{ body: people }],
    "GET /api/pre-approvals/OLD": [{ status: 410, body: { error: { code: "expired", message: "This pre-approval has expired." } } }],
  });
  render(<App />);
  expect(await screen.findByRole("alert")).toHaveTextContent("expired");
  expect(await button("Check my cards")).toBeInTheDocument();
});

test("a failed start can be tried again", async () => {
  serve({ "GET /api/test-people": ["offline", { body: people }] });
  render(<App />);
  await userEvent.click(await button("Try again"));
  expect(await button("Check my cards")).toBeInTheDocument();
});
