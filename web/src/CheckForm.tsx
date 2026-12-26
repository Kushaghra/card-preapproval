import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ApiError, createPreApproval, type Applicant, type Person, type PreApproval } from "./api";
import { PROVINCES, wholeNumber } from "./format";

type Answers = Record<keyof Applicant, string>;
type Errors = Partial<Record<string, string>>;

const asAnswers = (a: Applicant): Answers => ({
  age: String(a.age),
  province: a.province,
  annualIncome: a.annualIncome.toLocaleString("en-US"),
  monthlyHousing: a.monthlyHousing.toLocaleString("en-US"),
});

function validate(answers: Answers): { errors: Errors; applicant: Applicant } {
  const errors: Errors = {};
  const number = (name: keyof Applicant, min: number, max: number, message: string) => {
    const n = wholeNumber(answers[name]);
    if (n === null || n < min || n > max) errors[name] = message;
    return n ?? 0;
  };
  const applicant = {
    age: number("age", 13, 120, "Enter an age from 13 to 120."),
    province: answers.province,
    annualIncome: number("annualIncome", 0, 10_000_000, "Enter a yearly income up to $10,000,000, in whole dollars."),
    monthlyHousing: number("monthlyHousing", 0, 100_000, "Enter a monthly amount up to $100,000, in whole dollars."),
  };
  return { errors, applicant };
}

interface Props {
  people: Person[];
  previous: PreApproval | null;
  onDone: (result: PreApproval) => void;
}

export function CheckForm({ people, previous, onDone }: Props) {
  const first = people[0]!;
  const [personId, setPersonId] = useState(previous?.personId ?? first.id);
  const [answers, setAnswers] = useState<Answers>(asAnswers(previous?.applicant ?? first.defaults));
  const [errors, setErrors] = useState<Errors>({});
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const form = useRef<HTMLFormElement>(null);

  // One key per set of answers. If a reply is lost and the person presses the
  // button again, the server recognises the key and does not check twice.
  const key = useRef(crypto.randomUUID());

  const change = (next: Partial<Answers>) => {
    setAnswers((a) => ({ ...a, ...next }));
    key.current = crypto.randomUUID();
  };

  useEffect(() => {
    if (Object.keys(errors).length > 0) form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus();
  }, [errors]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const { errors: found, applicant } = validate(answers);
    setErrors(found);
    setProblem(null);
    if (Object.keys(found).length > 0) return;

    setBusy(true);
    try {
      onDone(await createPreApproval(key.current, personId, applicant));
    } catch (e) {
      const error = e as ApiError;
      setErrors(error.fields);
      setProblem(error.message);
      setBusy(false);
    }
  }

  const field = (name: keyof Applicant, label: string, hint: string, control: (props: object) => ReactNode) => (
    <div className="field">
      <label htmlFor={name}>{label}</label>
      <span className="hint" id={`${name}-hint`}>
        {hint}
      </span>
      {control({
        id: name,
        "aria-describedby": errors[name] ? `${name}-hint ${name}-error` : `${name}-hint`,
        "aria-invalid": errors[name] ? true : undefined,
      })}
      {errors[name] && (
        <span className="error" id={`${name}-error`}>
          {errors[name]}
        </span>
      )}
    </div>
  );

  const text = (name: keyof Applicant) => (props: object) => (
    <input
      {...props}
      type="text"
      inputMode="numeric"
      autoComplete="off"
      value={answers[name]}
      onChange={(e) => change({ [name]: e.target.value })}
    />
  );

  return (
    <form ref={form} onSubmit={submit} noValidate>
      <h1>
        See which cards you’re <span className="together">pre-approved</span> for
      </h1>
      <p className="lead">This is a soft check, so it would not affect a credit score. Pick a test person to begin.</p>

      <fieldset className="people">
        <legend>Test person</legend>
        {people.map((p) => (
          <label key={p.id} className="person">
            <input
              type="radio"
              name="person"
              checked={p.id === personId}
              onChange={() => {
                setPersonId(p.id);
                change(asAnswers(p.defaults));
                setErrors({});
                setProblem(null);
              }}
            />
            <span>
              <strong>{p.name}</strong>
              <span>{p.about}</span>
            </span>
          </label>
        ))}
      </fieldset>

      <fieldset className="details">
        <legend>Their details</legend>
        {field("annualIncome", "Yearly income", "Before tax, in dollars", text("annualIncome"))}
        {field("monthlyHousing", "Monthly housing cost", "Rent or mortgage, in dollars", text("monthlyHousing"))}
        {field("age", "Age", "Only used to check the legal age", text("age"))}
        {field("province", "Province or territory", "Sets the legal age, 18 or 19", (props) => (
          <select {...props} value={answers.province} onChange={(e) => change({ province: e.target.value })}>
            {Object.entries(PROVINCES).map(([code, name]) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
          </select>
        ))}
      </fieldset>

      {problem && (
        <div className="notice bad" role="alert">
          <p>{problem}</p>
        </div>
      )}
      <button className="main" type="submit" aria-disabled={busy}>
        {busy ? "Checking…" : "Check my cards"}
      </button>
    </form>
  );
}
