export interface Applicant {
  age: number;
  province: string;
  annualIncome: number;
  monthlyHousing: number;
}

export interface Person {
  id: string;
  name: string;
  about: string;
  defaults: Applicant;
}

export interface Check {
  code: string;
  label: string;
  passed: boolean;
  actual: string;
  needed: string;
  message?: string;
}

export interface CardDecision {
  cardId: string;
  name: string;
  summary: string;
  annualFee: number;
  interestRateBps: number;
  deposit: number;
  preApproved: boolean;
  creditLimit?: number;
  checks: Check[];
}

export interface Application {
  reference: string;
  cardId: string;
  creditLimit: number;
  createdAt: string;
}

export interface PreApproval {
  id: string;
  createdAt: string;
  expiresAt: string;
  personId: string;
  applicant: Applicant;
  policyVersion: string;
  cards: CardDecision[];
  application: Application | null;
}

export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly fields: Record<string, string> = {},
  ) {
    super(message);
  }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`/api${path}`, init);
  } catch {
    throw new ApiError("offline", "We could not reach the server. Check your connection and try again.");
  }
  const body = await response.json().catch(() => null);
  if (response.ok && body !== null) return body as T;
  throw new ApiError(
    body?.error?.code ?? "unknown",
    body?.error?.message ?? "Something went wrong on our side. Try again.",
    body?.error?.fields,
  );
}

const post = (body: unknown, headers: Record<string, string> = {}): RequestInit => ({
  method: "POST",
  headers: { "Content-Type": "application/json", ...headers },
  body: JSON.stringify(body),
});

export const getPeople = () => call<Person[]>("/test-people");

export const getPreApproval = (id: string) => call<PreApproval>(`/pre-approvals/${encodeURIComponent(id)}`);

/** Sending the same answers again with the same key returns the first result. */
export const createPreApproval = (key: string, personId: string, applicant: Applicant) =>
  call<PreApproval>("/pre-approvals", post({ personId, ...applicant }, { "Idempotency-Key": key }));

export const applyForCard = (id: string, cardId: string) =>
  call<Application>(`/pre-approvals/${encodeURIComponent(id)}/application`, post({ cardId }));
