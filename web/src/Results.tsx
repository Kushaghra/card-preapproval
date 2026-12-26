import { useEffect, useRef, useState } from "react";
import { ApiError, applyForCard, type Application, type CardDecision, type Person, type PreApproval } from "./api";
import { day, dollars, percent } from "./format";

interface Props {
  result: PreApproval;
  person?: Person;
  onApplied: (application: Application) => void;
  onBack: () => void;
}

export function Results({ result, person, onApplied, onBack }: Props) {
  const [applying, setApplying] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const confirmation = useRef<HTMLDivElement>(null);
  const { application } = result;

  // Move screen readers and keyboards to the new content.
  useEffect(() => {
    if (application) confirmation.current?.focus();
    else heading.current?.focus();
  }, [application]);

  async function apply(cardId: string) {
    if (applying) return;
    setApplying(cardId);
    setProblem(null);
    try {
      onApplied(await applyForCard(result.id, cardId));
    } catch (e) {
      setProblem((e as ApiError).message);
    } finally {
      setApplying(null);
    }
  }

  const offers = result.cards.filter((c) => c.preApproved);
  const others = result.cards.filter((c) => !c.preApproved);
  const applied = result.cards.find((c) => c.cardId === application?.cardId);
  const who = person ? `${person.name} is` : "You’re";

  return (
    <section>
      <button className="quiet" onClick={onBack}>
        Change the answers
      </button>
      <h1 ref={heading} tabIndex={-1}>
        {who} {offers.length === 0 && "not "}
        <span className="together">pre-approved</span>{" "}
        {offers.length === 0 ? "for a card right now" : `for ${offers.length} ${offers.length === 1 ? "card" : "cards"}`}
      </h1>
      <p className="lead">
        {offers.length === 0
          ? "Each card below shows what stood in the way."
          : `${offers.length === 1 ? "This offer is" : "These offers are"} good until ${day(result.expiresAt)}.`}
      </p>

      {application && applied && (
        <div className="notice good" ref={confirmation} tabIndex={-1} role="status">
          <p>
            <strong>Application received for {applied.name}.</strong> The credit limit is{" "}
            {dollars(application.creditLimit)} and the reference is {application.reference}.
          </p>
        </div>
      )}
      {problem && (
        <div className="notice bad" role="alert">
          <p>{problem}</p>
        </div>
      )}

      <ul className="cards">
        {offers.map((c) => (
          <li key={c.cardId} className="card">
            <CardFace card={c} />
            <div className="body">
              <h2>{c.name}</h2>
              <p>{c.summary}</p>
              <dl className="terms">
                <Term name="Credit limit" value={dollars(c.creditLimit ?? 0)} />
                <Term name="Interest rate" value={percent(c.interestRateBps)} />
                <Term name="Yearly fee" value={c.annualFee ? dollars(c.annualFee) : "None"} />
                {c.deposit > 0 && <Term name="Deposit" value={dollars(c.deposit)} />}
              </dl>
              {!application && (
                <button className="main" onClick={() => apply(c.cardId)} aria-disabled={applying !== null}>
                  {applying === c.cardId ? "Sending…" : `Apply for ${c.name}`}
                </button>
              )}
              <HowDecided card={c} />
            </div>
          </li>
        ))}
        {others.map((c) => (
          <li key={c.cardId} className="card no">
            <CardFace card={c} />
            <div className="body">
              <h2>{c.name}</h2>
              <p>Not pre-approved, because:</p>
              <ul className="reasons">
                {c.checks
                  .filter((k) => !k.passed)
                  .map((k) => (
                    <li key={k.code}>{k.message}</li>
                  ))}
              </ul>
              <HowDecided card={c} />
            </div>
          </li>
        ))}
      </ul>
      <p className="hint">Decided with rule set {result.policyVersion}.</p>
    </section>
  );
}

function Term({ name, value }: { name: string; value: string }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function CardFace({ card }: { card: CardDecision }) {
  return (
    <div className={`face ${card.cardId}`} aria-hidden="true">
      <span>Alder</span>
      <span>{card.name.replace("Alder ", "")}</span>
    </div>
  );
}

function HowDecided({ card }: { card: CardDecision }) {
  return (
    <details>
      <summary>
        How this was decided<span className="unseen"> for {card.name}</span>
      </summary>
      <div className="scroll">
        <table>
          <thead>
            <tr>
              <th scope="col">Rule</th>
              <th scope="col">Yours</th>
              <th scope="col">Needed</th>
              <th scope="col">Result</th>
            </tr>
          </thead>
          <tbody>
            {card.checks.map((k) => (
              <tr key={k.code}>
                <th scope="row">{k.label}</th>
                <td>{k.actual}</td>
                <td>{k.needed}</td>
                <td className={k.passed ? "met" : "unmet"}>{k.passed ? "Met" : "Not met"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}
