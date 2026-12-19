import { useMemo } from "react";
import { useExposedSecrets, useWebhookNamespace } from "@/api";
import type { JsonSchema, Variable } from "@/api";
import { Button, IconButton } from "@/ui";
import { AgentSelect } from "../triggers/AgentSelect";
import { BoundLines, BoundSelect, BoundSwitch, BoundText, useFieldError } from "../triggers/FormBits";
import { PromptField } from "../triggers/PromptField";
import { FieldView, MoreFields } from "../settings/form/FieldGroup";
import { SecretPicker } from "../settings/form/fields";
import { getAt, useForm } from "../settings/form/context";
import { describeObject } from "../settings/model/schema";
import { pathText } from "../settings/model/path";
import { EVENTS, PROVIDERS, SIGNATURE_BY_PROVIDER, SIGNATURE_WORDS, projectsFromLines, providerOf, retargetOps } from "./model";
import type { Provider } from "./model";

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const RARE = ["baseBranches", "headBranches", "draft", "fork", "states", "reviewStates", "excludeReviewStates", "requireBody", "markers", "textFields", "textLimit", "grouping"];

export interface WebhookFormProps {
  variables: readonly Variable[];
  /** the spec schema; without it the rarer rule fields are only in the YAML */
  schema: JsonSchema | null;
}

const same = (s: string) => s;
const keep = (l: string[]) => l;

/** Who may: a list of logins of the object `field`. Numeric ids stay in the spec as they are. */
function People({ field, label }: { field: "senders" | "authors" | "commenters"; label: string }) {
  return <BoundLines<string> path={["spec", field, "logins"]} label={label} show={same} read={keep} helper="Logins, one per line. Compared exactly." />;
}

const SECRET_NAME = ["spec", "signature", "secretRef", "name"];
const SECRET_KEY = ["spec", "signature", "secretRef", "key"];

function SignatureSecret() {
  const f = useForm();
  const shapes = useExposedSecrets(useWebhookNamespace()).data ?? [];
  const text = (p: string[]) => {
    const v = getAt(f.js, p);
    return typeof v === "string" ? v : "";
  };
  return (
    <>
      <SecretPicker
        shapes={shapes}
        name={text(SECRET_NAME)}
        secretKey={text(SECRET_KEY)}
        required
        disabled={f.readOnly}
        nameError={useFieldError(SECRET_NAME)}
        keyError={useFieldError(SECRET_KEY)}
        onName={(v) => f.ops.set(SECRET_NAME, v, `f:${pathText(SECRET_NAME)}`)}
        onKey={(v) => f.ops.set(SECRET_KEY, v, `f:${pathText(SECRET_KEY)}`)}
      />
      <p className="type-body-small trg-muted">The Secret in the cluster that holds the shared secret. Only its name is kept here; a value is never shown or typed.</p>
    </>
  );
}

export function WebhookForm({ variables, schema }: WebhookFormProps) {
  const f = useForm();
  const raw = getAt(f.js, ["spec"]);
  const spec = isObj(raw) ? raw : {};
  const provider = providerOf(spec);
  const sig = isObj(spec.signature) ? spec.signature : {};
  const sigType = String(sig.type ?? SIGNATURE_BY_PROVIDER[provider]);
  const rules = Array.isArray(spec.rules) ? spec.rules : [];
  const ruleSchema = useMemo(() => ((schema?.properties?.rules as JsonSchema | undefined)?.items as JsonSchema | undefined) ?? null, [schema]);

  const changeProvider = (to: string) => {
    const plan = retargetOps(spec, to as Provider);
    for (const [p, v] of plan.set) f.ops.set(p, v);
    for (const p of plan.remove) f.ops.remove(p);
  };

  const addRule = () => f.ops.append(["spec", "rules"], { name: `rule-${rules.length + 1}`, events: [{ name: EVENTS[provider][0] ?? "event" }], agent: "", prompt: "" });

  return (
    <>
      <div className="form__group" role="group" aria-label="Where it comes from">
        <h3 className="type-title-medium">Where it comes from</h3>
        <BoundSelect path={["spec", "provider"]} label="Provider" options={PROVIDERS.map((p) => ({ value: p, label: p }))} onPick={changeProvider} />
        <BoundSwitch path={["spec", "enabled"]} label="Enabled" fallback />
        <p className="type-body-small trg-muted">{SIGNATURE_WORDS[sigType] ?? `Signature method: ${sigType}.`}</p>
        <SignatureSecret />
        {provider === "GitHub" && <BoundLines<string> path={["spec", "repositories"]} label="Repositories" show={same} read={keep} helper="owner/name, one per line. A delivery from any other repository is ignored." />}
        {provider === "GitLab" && (
          <BoundLines<{ id: number; path?: string }>
            path={["spec", "projects"]}
            label="Projects"
            show={(p) => `${p.id}${p.path ? ` ${p.path}` : ""}`}
            read={projectsFromLines}
            helper="The project number, then its path if you like, one per line. Only the number is trusted."
          />
        )}
        {provider === "Generic" && (
          <>
            <BoundText path={["spec", "generic", "eventName"]} label="Event name" helper="The one event name every delivery has. To read it from a header instead, use the YAML." />
            <MoreFields count={4}>
              <BoundText path={["spec", "generic", "eventHeader"]} label="Header with the event name" />
              <BoundText path={["spec", "generic", "signatureHeader"]} label="Header with the signature" placeholder="X-Signature-256" />
              <BoundText path={["spec", "generic", "deliveryIdHeader"]} label="Header with the delivery id" />
              <BoundText path={["spec", "generic", "groupKeyPath"]} label="Field that joins deliveries into one piece of work" helper="Names joined by dots, such as incident.id." />
            </MoreFields>
          </>
        )}
      </div>

      {provider !== "Generic" && (
        <div className="form__group" role="group" aria-label="Who may">
          <h3 className="type-title-medium">Who may</h3>
          <People field="senders" label="Senders" />
          <People field="authors" label="Authors" />
          <People field="commenters" label="Commenters" />
        </div>
      )}

      <div className="form__group" role="group" aria-label="Rules">
        <h3 className="type-title-medium">Rules</h3>
        {rules.map((rule, i) => (
          <RuleForm key={i} index={i} rule={isObj(rule) ? rule : {}} provider={provider} variables={variables} ruleSchema={ruleSchema} canRemove={rules.length > 1} />
        ))}
        {!f.readOnly && (
          <div>
            <Button variant="outlined" icon="add" onClick={addRule}>
              Add a rule
            </Button>
          </div>
        )}
      </div>
    </>
  );
}

interface RuleProps {
  index: number;
  rule: Record<string, unknown>;
  provider: Provider;
  variables: readonly Variable[];
  ruleSchema: JsonSchema | null;
  canRemove: boolean;
}

function RuleForm({ index, rule, provider, variables, ruleSchema, canRemove }: RuleProps) {
  const f = useForm();
  const base = useMemo(() => ["spec", "rules", index] as const, [index]);
  const events = Array.isArray(rule.events) ? rule.events : [];
  const more = useMemo(() => (ruleSchema ? describeObject(ruleSchema, base).filter((d) => RARE.includes(d.key)) : []), [ruleSchema, base]);
  const kinds = EVENTS[provider];
  const name = `Rule ${index + 1}`;
  return (
    <section className="trg-rule" aria-label={name}>
      <div className="trg-rule__head">
        <h4 className="type-title-small">{name}</h4>
        {canRemove && !f.readOnly && <IconButton icon="delete" label={`Remove rule ${name}`} onClick={() => f.ops.remove([...base])} />}
      </div>
      <BoundText path={[...base, "name"]} label="Rule name" required />
      {events.map((_ev, j) => (
        <div key={j} className="trg-event">
          {kinds.length > 0 ? (
            <BoundSelect path={[...base, "events", j, "name"]} label="Event" options={kinds.map((k) => ({ value: k, label: k }))} />
          ) : (
            <BoundText path={[...base, "events", j, "name"]} label="Event" required helper="Any name, as the sender gives it." />
          )}
          {provider !== "Generic" && (
            <BoundLines<string> path={[...base, "events", j, "actions"]} label="Actions" show={same} read={keep} rows={2} helper="One per line, such as opened or synchronize. Empty is every action." />
          )}
          {events.length > 1 && !f.readOnly && <IconButton icon="close" label="Remove this event" onClick={() => f.ops.remove([...base, "events", j])} />}
        </div>
      ))}
      {!f.readOnly && provider !== "Generic" && (
        <div>
          <Button variant="text" icon="add" onClick={() => f.ops.append([...base, "events"], { name: kinds.find((k) => !events.some((e) => isObj(e) && e.name === k)) ?? kinds[0] })}>
            Add an event
          </Button>
        </div>
      )}
      <AgentSelect value={typeof rule.agent === "string" ? rule.agent : ""} onChange={(v) => f.ops.set([...base, "agent"], v)} disabled={f.readOnly} error={f.problems.get(`spec.rules[${index}].agent`)?.[0]} />
      <BoundText path={[...base, "policyRef", "name"]} label="Run policy" helper="Which RunPolicy limits the runs of this rule. Empty uses the defaults of the service." />
      <PromptField
        label="Prompt"
        value={typeof rule.prompt === "string" ? rule.prompt : ""}
        onChange={(v) => f.ops.set([...base, "prompt"], v, `f:prompt${index}`)}
        variables={variables}
        variablesHelp="A Go template. Text written by the sender is only in it when the rule opts in."
        error={f.problems.get(`spec.rules[${index}].prompt`)?.[0]}
        disabled={f.readOnly}
      />
      {more.length > 0 && (
        <MoreFields count={more.length}>
          {more.map((d) => (
            <FieldView key={d.key} desc={d} path={d.path} />
          ))}
        </MoreFields>
      )}
    </section>
  );
}
