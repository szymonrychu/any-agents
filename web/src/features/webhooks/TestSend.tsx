import { useState } from "react";
import { useTestWebhook } from "@/api";
import type { WebhookTestResult } from "@/api";
import { Button, TextArea } from "@/ui";
import { fillPrompt } from "../triggers/format";

export interface TestSendProps {
  id: string;
  payload: string;
  onPayload: (text: string) => void;
  /** The prompt as it is in the form now. */
  prompt: string;
  /** The form has changes that are not saved; the server tests the saved prompt. */
  dirty: boolean;
}

function parse(text: string): Record<string, unknown> | null {
  try {
    const v: unknown = JSON.parse(text);
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

/** "Send a test": a sample payload, what the prompt becomes with it, and the server's answer. */
export function TestSend({ id, payload, onPayload, prompt, dirty }: TestSendProps) {
  const test = useTestWebhook(id);
  const [result, setResult] = useState<WebhookTestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const parsed = parse(payload);
  const invalid = parsed === null;

  const send = async () => {
    setError(null);
    setResult(null);
    try {
      setResult(await test.mutateAsync(payload));
    } catch (e) {
      setError(e instanceof Error ? e.message : "The test did not go through.");
    }
  };

  return (
    <div className="trg-test">
      <TextArea
        label="Sample payload (JSON)"
        value={payload}
        rows={6}
        onChange={(e) => {
          onPayload(e.target.value);
          setResult(null);
        }}
        error={invalid ? "This is not a JSON object." : undefined}
        helper="The fields of the payload are the variables the prompt can use."
        className="trg-mono"
      />
      <div>
        <h3 className="type-title-small">The prompt with this payload</h3>
        <pre className="trg-pre" data-testid="prompt-preview">
          {parsed ? fillPrompt(prompt, parsed) : "Fix the payload to see the prompt."}
        </pre>
      </div>
      {dirty && <p className="type-body-small trg-muted">The server tests the saved prompt, not the changes you have not saved.</p>}
      <div>
        <Button variant="outlined" icon="send" onClick={() => void send()} disabled={invalid || test.isPending}>
          {test.isPending ? "Sending" : "Send the test"}
        </Button>
      </div>
      {error && (
        <p role="alert" className="type-body-medium trg-unknown">
          {error}
        </p>
      )}
      {result && (
        <div role="status" data-testid="test-result">
          <p className="type-title-small">{result.signatureOk ? "Test sent. The signature is fine." : "Test sent. The signature did not match."}</p>
          <pre className="trg-pre">{result.renderedPrompt}</pre>
        </div>
      )}
    </div>
  );
}
