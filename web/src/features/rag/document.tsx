import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import type { ReactNode } from "react";
import { useDeleteRagDocument, useLinkRagDocuments, useRagDocument, useSetRagMeta, useUnlinkRagDocuments } from "@/api";
import type { RagDocument, RagRelated } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Button, IconButton, Isolate, Select, Switch, TextField, useSnackbar } from "@/ui";
import { addressOf, searchOf } from "./address";
import { ConfirmDelete } from "./collections";
import { Anchor, RelatedLinks } from "./Related";
import "./rag.css";

function Facts({ rows, label, testid }: { rows: [string, ReactNode][]; label: string; testid?: string }) {
  return (
    <dl className="rag-facts type-body-medium" aria-label={label} data-testid={testid}>
      {rows.map(([k, v]) => (
        <div key={k} className="rag-fact">
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function Source({ d }: { d: RagDocument }) {
  const [rendered, setRendered] = useState(false);
  return (
    <section aria-labelledby="rag-source-title" data-testid="rag-document">
      <div className="rag-source-head">
        <h2 id="rag-source-title" className="type-title-medium">
          Source
        </h2>
        <Switch label="Rendered" checked={rendered} onChange={setRendered} />
      </div>
      {rendered ? (
        <Markdown text={d.lines.map((l) => l.text).join("\n")} />
      ) : (
        <ol className="rag-lines type-body-small">
          {d.lines.map((l) => (
            <li key={l.n} className="rag-line" value={l.n} data-hit={l.hit ? "true" : undefined} data-testid={l.hit ? "rag-line-hit" : undefined}>
              <code>{l.text}</code>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}

const RELATIONS = ["relates_to", "builds_on", "derived_from", "contradicts", "supersedes", "see_also"].map((r) => ({ value: r, label: r }));

function useFail() {
  const snackbar = useSnackbar();
  return (e: Error) => snackbar.show({ message: e.message });
}

function MetaEditor({ d }: { d: RagDocument }) {
  const fail = useFail();
  const set = useSetRagMeta(d.collection, d.path);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  return (
    <section aria-labelledby="rag-meta-edit-title" className="rag-filters">
      <h2 id="rag-meta-edit-title" className="type-title-medium">
        Edit meta
      </h2>
      <TextField label="Meta key" value={key} onChange={(e) => setKey(e.target.value)} />
      <TextField label="Meta value" value={value} onChange={(e) => setValue(e.target.value)} />
      <div className="rag-pager">
        <Button
          variant="tonal"
          disabled={set.isPending || !key.trim()}
          onClick={() =>
            set.mutate(
              { set: { [key.trim()]: value } },
              {
                onSuccess: () => {
                  setKey("");
                  setValue("");
                },
                onError: fail,
              },
            )
          }
        >
          Set meta
        </Button>
        <Button variant="outlined" disabled={set.isPending || !(key.trim() in d.meta)} onClick={() => set.mutate({ unset: [key.trim()] }, { onError: fail })}>
          Remove meta key
        </Button>
      </div>
    </section>
  );
}

function LinkEditor({ d }: { d: RagDocument }) {
  const fail = useFail();
  const link = useLinkRagDocuments();
  const [target, setTarget] = useState("");
  const [relation, setRelation] = useState("relates_to");
  const slash = target.indexOf("/");
  const to = {
    collection: target.slice(0, slash),
    path: target.slice(slash + 1),
  };
  return (
    <section aria-labelledby="rag-link-edit-title" className="rag-filters">
      <h2 id="rag-link-edit-title" className="type-title-medium">
        Add link
      </h2>
      <TextField label="Link target" helper="collection/path" value={target} onChange={(e) => setTarget(e.target.value)} />
      <Select label="Relation" value={relation} onChange={setRelation} options={RELATIONS} />
      <div>
        <Button
          variant="tonal"
          disabled={link.isPending || slash < 1 || slash === target.length - 1}
          onClick={() =>
            link.mutate(
              {
                from: { collection: d.collection, path: d.path },
                to,
                relation,
              },
              { onSuccess: () => setTarget(""), onError: fail },
            )
          }
        >
          Add link
        </Button>
      </div>
    </section>
  );
}

function OutLinks({ d }: { d: RagDocument }) {
  const fail = useFail();
  const unlink = useUnlinkRagDocuments();
  const drop = (r: RagRelated) =>
    unlink.mutate(
      {
        from: { collection: d.collection, path: d.path },
        to: { collection: r.collection, path: r.path },
        relation: r.relation,
      },
      { onError: fail },
    );
  return (
    <>
      <RelatedLinks items={d.out} label="This document links to" />
      <ul className="rag-related" aria-label="Remove links">
        {d.out.map((r) => (
          <li key={`${r.collection}/${r.path}/${r.relation}`}>
            <IconButton icon="close" label={`Remove ${r.relation} link to ${r.path}`} disabled={r.ingest || unlink.isPending} onClick={() => drop(r)} />
          </li>
        ))}
      </ul>
    </>
  );
}

function DeleteDocument({ d }: { d: RagDocument }) {
  const navigate = useNavigate();
  const fail = useFail();
  const snackbar = useSnackbar();
  const remove = useDeleteRagDocument(d.collection, d.path);
  const [asking, setAsking] = useState(false);
  const confirm = () =>
    remove.mutate(undefined, {
      onSuccess: () => {
        snackbar.show({ message: "Document deleted" });
        void navigate({
          href: `/rag/collections/${encodeURIComponent(d.collection)}`,
        });
      },
      onError: (e) => {
        setAsking(false);
        fail(e);
      },
    });
  return (
    <div>
      <Button variant="outlined" icon="delete" onClick={() => setAsking(true)}>
        Delete document
      </Button>
      <ConfirmDelete open={asking} title={`Delete ${d.path}?`} pending={remove.isPending} onConfirm={confirm} onClose={() => setAsking(false)}>
        <p>The document and its links are removed.</p>
      </ConfirmDelete>
    </div>
  );
}

function Body({ d }: { d: RagDocument }) {
  const frontMatter = Object.entries(d.frontMatter).map(([k, v]): [string, ReactNode] => [k, typeof v === "string" ? v : JSON.stringify(v)]);
  const meta = Object.entries(d.meta).map(([k, v]): [string, ReactNode] => [
    k,
    <Anchor
      key={k}
      to={`/rag/meta${searchOf([
        ["key", k],
        ["value", v],
      ])}`}
    >
      {v}
    </Anchor>,
  ]);
  return (
    <div className="rag-detail">
      {d.chunk && (
        <blockquote className="rag-hit type-body-medium" data-testid="rag-hit">
          {d.chunk.heading && <strong>{d.chunk.heading}</strong>}
          <Isolate>{d.chunk.text}</Isolate>
        </blockquote>
      )}
      <Source d={d} />
      <Facts
        label="Details"
        testid="rag-details"
        rows={[
          ["Version", d.version],
          ["Size", `${d.sizeBytes} bytes`],
          ["Status", d.deleted ? `${d.status}, deleted` : d.status],
          ["Updated", d.updatedAt],
          ["Read groups", d.readGroups.join(", ") || "none"],
          ["Write groups", d.writeGroups.join(", ") || "none"],
        ]}
      />
      {frontMatter.length > 0 && <Facts label="Front matter" testid="rag-front-matter" rows={frontMatter} />}
      {meta.length > 0 && <Facts label="Meta" testid="rag-meta" rows={meta} />}
      <section aria-labelledby="rag-out-title" data-testid="rag-links">
        <h2 id="rag-out-title" className="type-title-medium">
          This document links to
        </h2>
        {d.out.length === 0 ? <p className="type-body-medium rag-muted">No links.</p> : <OutLinks d={d} />}
        <h2 id="rag-in-title" className="type-title-medium">
          Linked from
        </h2>
        {d.in.length === 0 ? <p className="type-body-medium rag-muted">No links.</p> : <RelatedLinks items={d.in} label="Linked from" />}
      </section>
      <MetaEditor d={d} />
      <LinkEditor d={d} />
      <DeleteDocument d={d} />
      {d.similar.length > 0 && (
        <section aria-labelledby="rag-similar-title">
          <h2 id="rag-similar-title" className="type-title-medium">
            Similar documents
          </h2>
          <ul className="rag-related" aria-label="Similar documents">
            {d.similar.map((s) => (
              <li key={`${s.collection}/${s.path}`} className="type-body-medium">
                <Anchor to={addressOf(s)}>
                  <Isolate>{`${s.collection}/${s.path}`}</Isolate>
                </Anchor>{" "}
                <span className="rag-muted">{s.score.toFixed(2)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

export default function RagDocumentPage() {
  const { collection, _splat } = useParams({ strict: false });
  const chunk = new URLSearchParams(useLocation().searchStr).get("chunk") ?? undefined;
  const doc = useRagDocument(collection, _splat, chunk);
  return (
    <>
      <PaneHeader title={_splat ?? "Document"} subtitle={collection} />
      <QueryGate query={doc} what="The document did not load">
        {(d) => <Body d={d} />}
      </QueryGate>
    </>
  );
}
