import { useCallback, useEffect, useState } from "react";
import { ApiError, getPeople, getPreApproval, type Person, type PreApproval } from "./api";
import { CheckForm } from "./CheckForm";
import { Results } from "./Results";

const idFromAddress = () => /^#\/check\/([A-Za-z0-9]+)$/.exec(window.location.hash)?.[1] ?? null;

export function App() {
  const [people, setPeople] = useState<Person[]>([]);
  const [result, setResult] = useState<PreApproval | null>(null);
  const [id, setId] = useState(idFromAddress);
  const [problem, setProblem] = useState<string | null>(null);

  const loadPeople = useCallback(() => {
    setProblem(null);
    getPeople().then(setPeople, (e: ApiError) => setProblem(e.message));
  }, []);
  useEffect(loadPeople, [loadPeople]);

  // The address holds the check's ID, so reload and the back button work.
  useEffect(() => {
    const onChange = () => setId(idFromAddress());
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);

  useEffect(() => {
    if (id === null || result?.id === id) return;
    let current = true;
    getPreApproval(id).then(
      (r) => current && setResult(r),
      (e: ApiError) => {
        if (!current) return;
        setProblem(e.message);
        window.location.hash = "";
      },
    );
    return () => {
      current = false;
    };
  }, [id, result]);

  const shown = id !== null && result?.id === id ? result : null;

  return (
    <>
      <header className="top">
        <span className="brand">Alder</span>
        <span className="demo">Demo. The bank, the cards and the people are made up.</span>
      </header>
      <main>
        {problem && (
          <div className="notice bad" role="alert">
            <p>{problem}</p>
            {people.length === 0 && (
              <button className="quiet" onClick={loadPeople}>
                Try again
              </button>
            )}
          </div>
        )}
        {shown ? (
          <Results
            result={shown}
            person={people.find((p) => p.id === shown.personId)}
            onApplied={(application) => setResult({ ...shown, application })}
            onBack={() => {
              window.location.hash = "";
            }}
          />
        ) : id !== null && !problem ? (
          <p role="status">Loading your result…</p>
        ) : (
          people.length > 0 && (
            <CheckForm
              people={people}
              previous={result}
              onDone={(r) => {
                setProblem(null);
                setResult(r);
                window.location.hash = `/check/${r.id}`;
              }}
            />
          )
        )}
      </main>
    </>
  );
}
