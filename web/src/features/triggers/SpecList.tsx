const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function Value({ value }: { value: unknown }) {
  if (Array.isArray(value)) {
    if (value.every((v) => !isObj(v) && !Array.isArray(v))) return <>{value.map(String).join(", ") || "none"}</>;
    return (
      <ol className="trg-speclist__list">
        {value.map((v, i) => (
          <li key={i}>
            <Value value={v} />
          </li>
        ))}
      </ol>
    );
  }
  if (isObj(value)) return <List value={value} />;
  if (typeof value === "string" && value.includes("\n")) return <pre className="trg-pre">{value}</pre>;
  return <>{String(value)}</>;
}

function List({ value }: { value: Record<string, unknown> }) {
  return (
    <dl className="trg-speclist">
      {Object.entries(value).map(([k, v]) => (
        <div key={k} className="trg-speclist__row">
          <dt className="type-label-large">{k}</dt>
          <dd className="type-body-medium">
            <Value value={v} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Every property of a spec as plain text, for a read only object. Names and prompts are text, never markup. */
export function SpecList({ spec }: { spec: Record<string, unknown> }) {
  return <List value={spec} />;
}
