import { useState } from "react";
import { useTestWebhook } from "@/api";
import type { WebhookTestResult } from "@/api";
import { Button, TextArea, TextField, Isolate } from "@/ui";

export interface TestPanelProps {
  webhook: string;
  event: string;
  payload: string;
  onChange: (event: string, payload: string) => void;
  /** The form has changes that are not saved; the server tests the saved webhook. */
  dirty?: boolean;
}

function parse(text: string): Record<string, unknown> | null {
  try {
    const v: unknown = JSON.parse(text);
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

/** Asks what a delivery would do. It starts nothing and stores nothing, and the screen says so. */
export function TestPanel({ webhook, event, payload, onChange, dirty }: TestPanelProps) {
  const test = useTestWebhook(webhook);
  const [result, setResult] = useState<WebhookTestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const parsed = parse(payload);

  const check = async () => {
    setError(null);
    setResult(null);
    try {
      setResult(await test.mutateAsync({ event, payload: parsed! }));
    } catch (e) {
      setError(e instanceof Error ? e.message : "The test did not go through.");
    }
  };

  return (
    <div className="trg-test">
      <p className="type-body-medium trg-muted">This only shows what a delivery like this would do. It starts no run and is not stored.</p>
      <TextField label="Event" value={event} onChange={(e) => onChange(e.target.value, payload)} autoComplete="off" autoCapitalize="off" spellCheck={false} />
      <TextArea
        label="Sample payload (JSON)"
        value={payload}
        rows={8}
        onChange={(e) => {
          onChange(event, e.target.value);
          setResult(null);
        }}
        error={parsed === null ? "This is not a JSON object." : undefined}
        className="trg-mono"
      />
      {dirty && <p className="type-body-small trg-muted">The server tests the saved webhook, not the changes you have not saved.</p>}
      <div>
        <Button variant="outlined" icon="play_arrow" onClick={() => void check()} disabled={parsed === null || event.trim() === "" || test.isPending}>
          {test.isPending ? "Checking" : "Check what it would do"}
        </Button>
      </div>
      {error && (
        <p role="alert" className="type-body-medium trg-unknown">
          {error}
        </p>
      )}
      {result && (
        <div role="status" data-testid="test-result">
          <p className="type-title-small">{result.matched ? `Rule ${result.rule ?? ""} matches. Nothing was started.` : "No rule matches. Nothing was started."}</p>
          {result.agent && (
            <p className="type-body-medium">
              Agent: <Isolate>{result.agent.name}</Isolate>
              {result.title ? <>. Title: <Isolate>{result.title}</Isolate></> : ""}
              {result.groupKey ? <>. Joins: <Isolate>{result.groupKey}</Isolate></> : ""}
            </p>
          )}
          {result.prompt !== undefined && <pre className="trg-pre" data-testid="prompt-preview"><Isolate>{result.prompt}</Isolate></pre>}
          {result.problems.length > 0 && (
            <ul className="trg-unknown" data-testid="test-problems" aria-label={result.matched ? "Things to look at" : "Why it does not match"}>
              {result.problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}
