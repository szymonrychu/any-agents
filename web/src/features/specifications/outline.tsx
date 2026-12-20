import { useLocation, useParams } from "@tanstack/react-router";
import { useState } from "react";
import type { ReactNode } from "react";
import {
  useAddSpecCard,
  useDeleteSpecCard,
  useExplodeSpecCard,
  useImportSpecOutline,
  useJoinSpecCard,
  useMoveSpecCard,
  usePublishSpecOutline,
  usePutSpecDoc,
  useSpecDoc,
  useSpecOutline,
  useSpecPage,
  useSplitSpecCard,
  useUpdateSpecCard,
} from "@/api";
import type { SpecCard, SpecDocKind, SpecImplHeader } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Anchor } from "@/features/rag/Related";
import { ConfirmDelete } from "@/features/rag/collections";
import { PromptField } from "@/features/triggers/PromptField";
import { Button, Dialog, IconButton, Isolate, Menu, MenuItem, Select, Switch, TextArea, TextField, useSnackbar } from "@/ui";
import { specHref } from "./board";
import "./specifications.css";

interface Ctx {
  name: string;
  onAdd: (parent: number, position: number) => void;
  onEdit: (card: SpecCard) => void;
  onSplit: (card: SpecCard) => void;
  onDelete: (card: SpecCard) => void;
  onMove: (id: number, parent: number, position: number) => void;
  onJoin: (id: number) => void;
  onExplode: (id: number) => void;
}

interface Up {
  id: number;
  index: number;
  parentId: number;
}

function CardMenu({ card, index, siblings, up, ctx }: { card: SpecCard; index: number; siblings: SpecCard[]; up: Up | null; ctx: Ctx }) {
  const prev = siblings[index - 1];
  return (
    <Menu trigger={<IconButton icon="more_vert" label={`Actions for ${card.title}`} />}>
      <MenuItem onSelect={() => ctx.onEdit(card)}>Edit</MenuItem>
      <MenuItem onSelect={() => ctx.onAdd(card.id, card.children.length)}>Add child</MenuItem>
      {up && <MenuItem onSelect={() => ctx.onAdd(up.id, index + 1)}>Add sibling</MenuItem>}
      {up && (
        <MenuItem disabled={index === 0} onSelect={() => ctx.onMove(card.id, up.id, index - 1)}>
          Move up
        </MenuItem>
      )}
      {up && (
        <MenuItem disabled={index === siblings.length - 1} onSelect={() => ctx.onMove(card.id, up.id, index + 1)}>
          Move down
        </MenuItem>
      )}
      {up && (
        <MenuItem disabled={!prev} onSelect={() => prev && ctx.onMove(card.id, prev.id, prev.children.length)}>
          Indent
        </MenuItem>
      )}
      {up && (
        <MenuItem disabled={up.parentId === 0} onSelect={() => ctx.onMove(card.id, up.parentId, up.index + 1)}>
          Outdent
        </MenuItem>
      )}
      {up && <MenuItem onSelect={() => ctx.onSplit(card)}>Split</MenuItem>}
      {up && (
        <MenuItem disabled={!prev} onSelect={() => ctx.onJoin(card.id)}>
          Join into previous
        </MenuItem>
      )}
      <MenuItem onSelect={() => ctx.onExplode(card.id)}>Explode headings</MenuItem>
      <MenuItem onSelect={() => ctx.onDelete(card)}>Delete</MenuItem>
    </Menu>
  );
}

function Cards({ cards, up, ctx }: { cards: SpecCard[]; up: Up | null; ctx: Ctx }) {
  return (
    <ul className="spc-cardtree">
      {cards.map((c, i) => (
        <li key={c.id} className="spc-cardnode">
          <div className="spc-cardhead">
            <h3 className="type-title-small">
              <Isolate>{c.title}</Isolate>
            </h3>
            <CardMenu card={c} index={i} siblings={cards} up={up} ctx={ctx} />
          </div>
          {c.body && <Markdown text={c.body} />}
          {c.children.length > 0 && <Cards cards={c.children} up={{ id: c.id, index: i, parentId: up?.id ?? 0 }} ctx={ctx} />}
        </li>
      ))}
    </ul>
  );
}

type Open =
  | { mode: "add"; parent: number; position: number }
  | { mode: "edit"; card: SpecCard }
  | { mode: "split"; card: SpecCard }
  | { mode: "delete"; card: SpecCard }
  | { mode: "import" }
  | { mode: "publish" };

function useFail() {
  const snackbar = useSnackbar();
  return (e: Error) => snackbar.show({ message: e.message });
}

function FormDialog({ title, submit, label, disabled, pending, onClose, children }: { title: string; submit: () => void; label: string; disabled?: boolean; pending: boolean; onClose: () => void; children: ReactNode }) {
  return (
    <Dialog
      open
      onClose={onClose}
      title={title}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="filled" onClick={submit} disabled={pending || disabled}>
            {label}
          </Button>
        </>
      }
    >
      <div className="spc-form">{children}</div>
    </Dialog>
  );
}

function CardDialog({ name, kind, topic, open, onClose }: { name: string; kind: SpecDocKind; topic: string; open: Extract<Open, { mode: "add" | "edit" }>; onClose: () => void }) {
  const fail = useFail();
  const add = useAddSpecCard(name);
  const update = useUpdateSpecCard(name);
  const card = open.mode === "edit" ? open.card : null;
  const [title, setTitle] = useState(card?.title ?? "");
  const [body, setBody] = useState(card?.body ?? "");
  const submit = () =>
    card
      ? update.mutate({ id: card.id, patch: { title: title.trim(), body } }, { onSuccess: onClose, onError: fail })
      : add.mutate({ kind, topic, parent: open.mode === "add" ? open.parent : 0, position: open.mode === "add" ? open.position : 0, title: title.trim(), body }, { onSuccess: onClose, onError: fail });
  return (
    <FormDialog title={card ? "Edit card" : "Add card"} label="Save card" submit={submit} disabled={title.trim() === ""} pending={add.isPending || update.isPending} onClose={onClose}>
      <TextField label="Card title" value={title} onChange={(e) => setTitle(e.target.value)} />
      <PromptField label="Card body" value={body} onChange={setBody} variables={[]} variablesHelp="Markdown of the card." />
    </FormDialog>
  );
}

function SplitDialog({ name, card, onClose }: { name: string; card: SpecCard; onClose: () => void }) {
  const fail = useFail();
  const split = useSplitSpecCard(name);
  const [at, setAt] = useState("");
  const [title, setTitle] = useState("");
  return (
    <FormDialog
      title={`Split ${card.title}`}
      label="Split card"
      submit={() => split.mutate({ id: card.id, at: Number(at), title: title.trim() }, { onSuccess: onClose, onError: fail })}
      disabled={at.trim() === "" || Number.isNaN(Number(at)) || title.trim() === ""}
      pending={split.isPending}
      onClose={onClose}
    >
      <TextField label="Split at" inputMode="numeric" helper={`Character offset in the body, 1 to ${Math.max(card.body.length - 1, 1)}.`} value={at} onChange={(e) => setAt(e.target.value)} />
      <TextField label="New card title" value={title} onChange={(e) => setTitle(e.target.value)} />
    </FormDialog>
  );
}

function ImportDialog({ name, kind, topic, onClose }: { name: string; kind: SpecDocKind; topic: string; onClose: () => void }) {
  const fail = useFail();
  const imp = useImportSpecOutline(name);
  const [markdown, setMarkdown] = useState("");
  const [title, setTitle] = useState("");
  const [replace, setReplace] = useState(false);
  return (
    <FormDialog
      title="Import markdown"
      label="Import"
      submit={() => imp.mutate({ kind, topic, markdown, title: title.trim(), splitLevel: 0, replace }, { onSuccess: onClose, onError: fail })}
      disabled={markdown.trim() === ""}
      pending={imp.isPending}
      onClose={onClose}
    >
      <PromptField label="Markdown" value={markdown} onChange={setMarkdown} variables={[]} variablesHelp="Every heading becomes a card." />
      <TextField label="Root card title" helper="Used when the markdown has no single top heading." value={title} onChange={(e) => setTitle(e.target.value)} />
      <Switch label="Replace the existing cards" checked={replace} onChange={setReplace} />
    </FormDialog>
  );
}

const lines = (text: string) =>
  text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

function PublishDialog({ name, kind, topic, onClose }: { name: string; kind: SpecDocKind; topic: string; onClose: () => void }) {
  const fail = useFail();
  const publish = usePublishSpecOutline(name);
  const [note, setNote] = useState("");
  const [goal, setGoal] = useState("");
  const [architecture, setArchitecture] = useState("");
  const [techStack, setTechStack] = useState("");
  const [constraints, setConstraints] = useState("");
  const [reviewFocus, setReviewFocus] = useState("");
  const plan = kind === "impl_plan";
  const header: SpecImplHeader | undefined = plan ? { goal: goal.trim(), architecture: architecture.trim(), techStack: techStack.trim(), constraints: lines(constraints), reviewFocus: lines(reviewFocus) } : undefined;
  return (
    <FormDialog
      title="Publish outline"
      label="Publish"
      submit={() => publish.mutate({ kind, topic, header, note: note.trim() }, { onSuccess: onClose, onError: fail })}
      pending={publish.isPending}
      onClose={onClose}
    >
      {plan && (
        <>
          <TextField label="Goal" value={goal} onChange={(e) => setGoal(e.target.value)} />
          <TextField label="Architecture" value={architecture} onChange={(e) => setArchitecture(e.target.value)} />
          <TextField label="Tech stack" value={techStack} onChange={(e) => setTechStack(e.target.value)} />
          <TextArea label="Constraints" helper="One per line." value={constraints} onChange={(e) => setConstraints(e.target.value)} />
          <TextArea label="Review focus" helper="One per line." value={reviewFocus} onChange={(e) => setReviewFocus(e.target.value)} />
        </>
      )}
      <TextField label="Version note" value={note} onChange={(e) => setNote(e.target.value)} />
    </FormDialog>
  );
}

function DocEditor({ name, kind, topic, body, onDone }: { name: string; kind: SpecDocKind; topic: string; body: string; onDone: () => void }) {
  const snackbar = useSnackbar();
  const put = usePutSpecDoc(name);
  const [text, setText] = useState(body);
  const [note, setNote] = useState("");
  return (
    <div className="spc-form">
      <PromptField label="Markdown" value={text} onChange={setText} variables={[]} variablesHelp="Raw markdown of the document. Saving writes the next version." />
      <TextField label="Version note" value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="spc-actions">
        <Button
          disabled={put.isPending || text.trim() === ""}
          onClick={() => put.mutate({ kind, topic, body: text, note: note.trim() }, { onSuccess: onDone, onError: (e) => snackbar.show({ message: e.message }) })}
        >
          Save version
        </Button>
        <Button variant="text" onClick={onDone} disabled={put.isPending}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function Document({ name, kind, topic }: { name: string; kind: SpecDocKind; topic: string }) {
  const page = useSpecPage(name);
  const [picked, setPicked] = useState(0);
  const [editing, setEditing] = useState(false);
  const list = page.data?.documents.find((g) => g.kind === kind && g.topic === topic)?.versions ?? [];
  const current = picked || list[0]?.version || 0;
  const doc = useSpecDoc(page.isSuccess ? name : undefined, kind, current);
  return (
    <section aria-label="Document" className="spc-doc">
      {list.length > 0 && (
        <Select
          label="Version"
          value={String(current)}
          onChange={(v) => setPicked(Number(v))}
          options={list.map((v, i) => ({ value: String(v.version), label: `Version ${v.version}${i === 0 ? " (latest)" : ""}` }))}
        />
      )}
      <QueryGate query={doc} what="The document did not load">
        {(d) =>
          editing ? (
            <DocEditor
              name={name}
              kind={kind}
              topic={topic}
              body={d?.body ?? ""}
              onDone={() => {
                setPicked(0);
                setEditing(false);
              }}
            />
          ) : (
            <>
              {d === null ? <p className="type-body-medium spc-muted">Not written yet.</p> : <div data-testid="spec-doc"><Markdown text={d.body} /></div>}
              <div className="spc-actions">
                <Button variant="outlined" icon="edit" onClick={() => setEditing(true)}>
                  Edit document
                </Button>
              </div>
            </>
          )
        }
      </QueryGate>
    </section>
  );
}

export function OutlineDoc({ name, kind, topic = "" }: { name: string; kind: SpecDocKind; topic?: string }) {
  const outline = useSpecOutline(name, kind, topic);
  const fail = useFail();
  const [open, setOpen] = useState<Open | null>(null);
  const close = () => setOpen(null);
  const move = useMoveSpecCard(name);
  const join = useJoinSpecCard(name);
  const explode = useExplodeSpecCard(name);
  const remove = useDeleteSpecCard(name);
  const ctx: Ctx = {
    name,
    onAdd: (parent, position) => setOpen({ mode: "add", parent, position }),
    onEdit: (card) => setOpen({ mode: "edit", card }),
    onSplit: (card) => setOpen({ mode: "split", card }),
    onDelete: (card) => setOpen({ mode: "delete", card }),
    onMove: (id, parent, position) => move.mutate({ id, place: { parent, position } }, { onError: fail }),
    onJoin: (id) => join.mutate(id, { onError: fail }),
    onExplode: (id) => explode.mutate(id, { onError: fail }),
  };
  return (
    <div className="spc-panel">
      <QueryGate query={outline} what="The outline did not load">
        {(cards) => (
          <>
            <div className="spc-actions">
              {cards.length === 0 && (
                <Button variant="outlined" icon="add" onClick={() => setOpen({ mode: "add", parent: 0, position: 0 })}>
                  Add root card
                </Button>
              )}
              <Button variant="outlined" onClick={() => setOpen({ mode: "import" })}>
                Import markdown
              </Button>
              {cards.length > 0 && (
                <Button variant="tonal" onClick={() => setOpen({ mode: "publish" })}>
                  Publish outline
                </Button>
              )}
            </div>
            {cards.length === 0 ? <p className="type-body-medium spc-muted">No cards yet.</p> : <div data-testid="spec-outline"><Cards cards={cards} up={null} ctx={ctx} /></div>}
          </>
        )}
      </QueryGate>
      <Document name={name} kind={kind} topic={topic} />
      {(open?.mode === "add" || open?.mode === "edit") && <CardDialog name={name} kind={kind} topic={topic} open={open} onClose={close} />}
      {open?.mode === "split" && <SplitDialog name={name} card={open.card} onClose={close} />}
      {open?.mode === "import" && <ImportDialog name={name} kind={kind} topic={topic} onClose={close} />}
      {open?.mode === "publish" && <PublishDialog name={name} kind={kind} topic={topic} onClose={close} />}
      {open?.mode === "delete" && (
        <ConfirmDelete
          open
          title={`Delete ${open.card.title}?`}
          pending={remove.isPending}
          onClose={close}
          onConfirm={() => remove.mutate(open.card.id, { onSuccess: close, onError: (e) => { close(); fail(e); } })}
        >
          <p>The card and its children are removed from the outline.</p>
        </ConfirmDelete>
      )}
    </div>
  );
}

export default function DocPage() {
  const { spec, kind } = useParams({ strict: false });
  const { searchStr } = useLocation();
  const topic = new URLSearchParams(searchStr).get("topic") ?? "";
  return (
    <>
      <PaneHeader title={`${kind ?? "Document"}${topic ? ` ${topic}` : ""}`} subtitle={spec} />
      <div className="spc-detail">
        {spec && <Anchor to={specHref(spec)}>Back to the specification</Anchor>}
        {spec && kind && <OutlineDoc key={`${kind}/${topic}`} name={spec} kind={kind} topic={topic} />}
      </div>
    </>
  );
}
