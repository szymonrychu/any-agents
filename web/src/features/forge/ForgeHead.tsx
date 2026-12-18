import { useState } from "react";
import type { ForgeApproval } from "@/api";
import { Banner, Button, Isolate } from "@/ui";
import { checksWords, forgeBranches, forgeHeadline, safeLink, timeLeft } from "./model";

const FOLD_LINES = 6;
const FOLD_CHARS = 500;

/** Text the agent wrote: plain, isolated, line breaks kept, long text folded. Nothing in it becomes a link or markup. */
function AgentText({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > FOLD_CHARS || text.split("\n").length > FOLD_LINES;
  const cut = text.split("\n").slice(0, FOLD_LINES).join("\n").slice(0, FOLD_CHARS);
  return (
    <div className="forge__text-box">
      <p className="forge__text type-body-medium">
        <Isolate>{long && !all ? `${cut}...` : text}</Isolate>
      </p>
      {long && (
        <Button variant="text" size="small" aria-expanded={all} onClick={() => setAll((v) => !v)}>
          {all ? "Show less" : "Show all"}
        </Button>
      )}
    </div>
  );
}

/** What the agent asks for, above the changes: who, where, the text, the options that change what approving does, the checks. */
export function ForgeHead({ approval: a, now }: { approval: ForgeApproval; now: number }) {
  const link = safeLink(a.link);
  const branches = forgeBranches(a);
  const left = a.state === "pending" ? timeLeft(a.expiresAt, now) : null;
  return (
    <section className="forge__head" aria-label="The call">
      <h2 className="type-title-medium forge__headline">
        <Isolate>{forgeHeadline(a)}</Isolate>
      </h2>
      {branches && (
        <p className="type-label-large forge__branches">
          <Isolate>{branches}</Isolate>
        </p>
      )}
      {a.title && (
        <p className="type-title-small forge__title">
          <Isolate>{a.title}</Isolate>
        </p>
      )}
      {a.options.length > 0 && (
        <dl className="forge__options type-body-medium" aria-label="Options of the call">
          {a.options.map((o, i) => (
            <div key={i} className="forge__option">
              <dt>
                <Isolate>{o.name}</Isolate>
              </dt>
              <dd>
                <Isolate>{o.value}</Isolate>
              </dd>
            </div>
          ))}
        </dl>
      )}
      {a.text && <AgentText text={a.text} />}
      {a.link && !link && (
        <p className="type-body-medium">
          The link is not shown, because it is not https: <Isolate>{a.link}</Isolate>
        </p>
      )}
      {link && (
        <p className="type-body-medium">
          <a href={link.href} target="_blank" rel="noopener noreferrer">
            {link.host}
          </a>
        </p>
      )}
      {a.checks === "failed" ? <Banner tone="error">{checksWords(a.checks)}</Banner> : <p className="type-body-medium">{checksWords(a.checks)}</p>}
      {a.note && <Banner tone="warning">{a.note}</Banner>}
      {left && <p className="type-body-small">{left}</p>}
    </section>
  );
}
