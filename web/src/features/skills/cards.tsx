import { useState } from "react";
import type { ReactNode } from "react";
import {
  useAddSkillCard,
  useDeleteSkillCard,
  useExplodeSkillCard,
  useImportSkillOutline,
  useJoinSkillCard,
  useMoveSkillCard,
  useSkillDraft,
  useSkillTools,
  useSplitSkillCard,
  useUpdateSkillCard,
} from "@/api";
import type { SkillCard } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Markdown } from "@/features/agents/Markdown";
import { ConfirmDelete } from "@/features/rag/collections";
import { PromptField } from "@/features/triggers/PromptField";
import {
  Button,
  Dialog,
  IconButton,
  Isolate,
  Menu,
  MenuItem,
  TextField,
  useSnackbar,
} from "@/ui";
import "./skills.css";

interface Up {
  id: number;
  index: number;
  parentId: number;
}

interface Ctx {
  onAdd: (parent: number, position: number) => void;
  onEdit: (card: SkillCard) => void;
  onSplit: (card: SkillCard) => void;
  onDelete: (card: SkillCard) => void;
  onMove: (card: SkillCard, parent: number, position: number) => void;
  onJoin: (card: SkillCard) => void;
  onExplode: (card: SkillCard) => void;
}

type Open =
  | { mode: "add"; parent: number; position: number }
  | { mode: "edit"; card: SkillCard }
  | { mode: "split"; card: SkillCard }
  | { mode: "delete"; card: SkillCard }
  | { mode: "import" };

function useFail() {
  const snackbar = useSnackbar();
  return (e: Error) => snackbar.show({ message: e.message });
}

function CardMenu({
  card,
  index,
  siblings,
  up,
  ctx,
}: {
  card: SkillCard;
  index: number;
  siblings: SkillCard[];
  up: Up | null;
  ctx: Ctx;
}) {
  const prev = siblings[index - 1];
  const parent = up?.id ?? 0;
  return (
    <Menu
      trigger={
        <IconButton icon="more_vert" label={`Actions for ${card.title}`} />
      }
    >
      <MenuItem onSelect={() => ctx.onEdit(card)}>Edit</MenuItem>
      <MenuItem onSelect={() => ctx.onAdd(card.id, card.children.length)}>
        Add child
      </MenuItem>
      <MenuItem onSelect={() => ctx.onAdd(parent, index + 1)}>
        Add sibling
      </MenuItem>
      <MenuItem
        disabled={index === 0}
        onSelect={() => ctx.onMove(card, parent, index - 1)}
      >
        Move up
      </MenuItem>
      <MenuItem
        disabled={index === siblings.length - 1}
        onSelect={() => ctx.onMove(card, parent, index + 1)}
      >
        Move down
      </MenuItem>
      <MenuItem
        disabled={!prev}
        onSelect={() => prev && ctx.onMove(card, prev.id, prev.children.length)}
      >
        Indent
      </MenuItem>
      <MenuItem
        disabled={!up}
        onSelect={() => up && ctx.onMove(card, up.parentId, up.index + 1)}
      >
        Outdent
      </MenuItem>
      <MenuItem onSelect={() => ctx.onSplit(card)}>Split</MenuItem>
      <MenuItem disabled={!prev} onSelect={() => ctx.onJoin(card)}>
        Join into previous
      </MenuItem>
      <MenuItem onSelect={() => ctx.onExplode(card)}>Explode headings</MenuItem>
      <MenuItem onSelect={() => ctx.onDelete(card)}>Delete</MenuItem>
    </Menu>
  );
}

function Cards({
  cards,
  up,
  ctx,
}: {
  cards: SkillCard[];
  up: Up | null;
  ctx: Ctx;
}) {
  return (
    <ul className="skl-cardtree">
      {cards.map((c, i) => (
        <li key={c.id}>
          <div className="skl-cardhead">
            <h3 className="type-title-small">
              <Isolate>{c.title}</Isolate>
            </h3>
            <CardMenu card={c} index={i} siblings={cards} up={up} ctx={ctx} />
          </div>
          {c.body && <Markdown text={c.body} />}
          {c.children.length > 0 && (
            <Cards
              cards={c.children}
              up={{ id: c.id, index: i, parentId: up?.id ?? 0 }}
              ctx={ctx}
            />
          )}
        </li>
      ))}
    </ul>
  );
}

function FormDialog({
  title,
  submit,
  label,
  disabled,
  pending,
  onClose,
  children,
}: {
  title: string;
  submit: () => void;
  label: string;
  disabled?: boolean;
  pending: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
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
          <Button
            variant="filled"
            onClick={submit}
            disabled={pending || disabled}
          >
            {label}
          </Button>
        </>
      }
    >
      <div className="skl-form">{children}</div>
    </Dialog>
  );
}

function CardDialog({
  name,
  open,
  onClose,
}: {
  name: string;
  open: Extract<Open, { mode: "add" | "edit" }>;
  onClose: () => void;
}) {
  const fail = useFail();
  const add = useAddSkillCard(name);
  const update = useUpdateSkillCard();
  const card = open.mode === "edit" ? open.card : null;
  const [title, setTitle] = useState(card?.title ?? "");
  const [body, setBody] = useState(card?.body ?? "");
  const done = { onSuccess: onClose, onError: fail };
  const submit = () =>
    card
      ? update.mutate(
          { id: card.id, patch: { rev: card.rev, title: title.trim(), body } },
          done,
        )
      : open.mode === "add" &&
        add.mutate(
          {
            parent: open.parent,
            position: open.position,
            title: title.trim(),
            body,
          },
          done,
        );
  return (
    <FormDialog
      title={card ? "Edit card" : "Add card"}
      label="Save card"
      submit={submit}
      disabled={title.trim() === ""}
      pending={add.isPending || update.isPending}
      onClose={onClose}
    >
      <TextField
        label="Card title"
        value={title}
        onChange={(e) => setTitle(e.target.value)}
      />
      <PromptField
        label="Card body"
        value={body}
        onChange={setBody}
        variables={[]}
        variablesHelp="Markdown of the card. Mention another skill as [[skill:name]] and a tool as [[tool:server/name]]."
      />
      <ToolSuggestions body={body} onChange={setBody} />
    </FormDialog>
  );
}

export function ToolSuggestions({ body, onChange }: { body: string; onChange: (body: string) => void }) {
  const tools = useSkillTools().data ?? [];
  const open = /\[\[tool:([^\]\s]*)$/.exec(body);
  if (!open) return null;
  const typed = (open[1] ?? "").toLowerCase();
  const hits = tools.filter((t) => !t.gone && `${t.server}/${t.name}`.toLowerCase().includes(typed)).slice(0, 8);
  if (hits.length === 0) return null;
  return (
    <div role="group" aria-label="Tools">
      {hits.map((t) => (
        <Button key={t.id} variant="outlined" size="small" aria-label={`${t.server}/${t.name}`} onClick={() => onChange(`${body.slice(0, open.index)}[[tool:${t.server}/${t.name}]]`)}>
          {`${t.server}/${t.name}`}
        </Button>
      ))}
    </div>
  );
}

function SplitDialog({
  card,
  onClose,
}: {
  card: SkillCard;
  onClose: () => void;
}) {
  const fail = useFail();
  const split = useSplitSkillCard();
  const [at, setAt] = useState("");
  const [title, setTitle] = useState("");
  return (
    <FormDialog
      title={`Split ${card.title}`}
      label="Split card"
      submit={() =>
        split.mutate(
          {
            id: card.id,
            rev: card.rev,
            offset: Number(at),
            title: title.trim(),
          },
          { onSuccess: onClose, onError: fail },
        )
      }
      disabled={
        at.trim() === "" || Number.isNaN(Number(at)) || title.trim() === ""
      }
      pending={split.isPending}
      onClose={onClose}
    >
      <TextField
        label="Split at"
        inputMode="numeric"
        helper={`Character offset in the body, 1 to ${Math.max(card.body.length - 1, 1)}.`}
        value={at}
        onChange={(e) => setAt(e.target.value)}
      />
      <TextField
        label="New card title"
        value={title}
        onChange={(e) => setTitle(e.target.value)}
      />
    </FormDialog>
  );
}

function ImportDialog({
  name,
  draftRev,
  onClose,
}: {
  name: string;
  draftRev: number;
  onClose: () => void;
}) {
  const fail = useFail();
  const imp = useImportSkillOutline(name);
  const [markdown, setMarkdown] = useState("");
  return (
    <FormDialog
      title="Import SKILL.md"
      label="Import"
      submit={() =>
        imp.mutate(
          { markdown, draftRev },
          { onSuccess: onClose, onError: fail },
        )
      }
      disabled={markdown.trim() === ""}
      pending={imp.isPending}
      onClose={onClose}
    >
      <PromptField
        label="SKILL.md"
        value={markdown}
        onChange={setMarkdown}
        variables={[]}
        variablesHelp="The whole file replaces the cards of the draft."
      />
    </FormDialog>
  );
}

export function CardsTab({ name }: { name: string }) {
  const draft = useSkillDraft(name);
  const fail = useFail();
  const [open, setOpen] = useState<Open | null>(null);
  const close = () => setOpen(null);
  const move = useMoveSkillCard();
  const join = useJoinSkillCard();
  const explode = useExplodeSkillCard();
  const remove = useDeleteSkillCard();
  const ctx: Ctx = {
    onAdd: (parent, position) => setOpen({ mode: "add", parent, position }),
    onEdit: (card) => setOpen({ mode: "edit", card }),
    onSplit: (card) => setOpen({ mode: "split", card }),
    onDelete: (card) => setOpen({ mode: "delete", card }),
    onMove: (card, parent, position) =>
      move.mutate(
        { id: card.id, place: { rev: card.rev, parent, position } },
        { onError: fail },
      ),
    onJoin: (card) =>
      join.mutate({ id: card.id, rev: card.rev }, { onError: fail }),
    onExplode: (card) =>
      explode.mutate({ id: card.id, rev: card.rev }, { onError: fail }),
  };
  return (
    <QueryGate query={draft} what="The cards did not load">
      {(d) => (
        <>
          <div className="skl-actions">
            <Button
              variant="outlined"
              icon="add"
              onClick={() =>
                setOpen({ mode: "add", parent: 0, position: d.cards.length })
              }
            >
              Add root card
            </Button>
            <Button
              variant="outlined"
              onClick={() => setOpen({ mode: "import" })}
            >
              Import SKILL.md
            </Button>
          </div>
          {d.cards.length === 0 ? (
            <p className="type-body-medium skl-muted">No cards yet.</p>
          ) : (
            <div data-testid="skill-cards">
              <Cards cards={d.cards} up={null} ctx={ctx} />
            </div>
          )}
          {(open?.mode === "add" || open?.mode === "edit") && (
            <CardDialog name={name} open={open} onClose={close} />
          )}
          {open?.mode === "split" && (
            <SplitDialog card={open.card} onClose={close} />
          )}
          {open?.mode === "import" && (
            <ImportDialog name={name} draftRev={d.draftRev} onClose={close} />
          )}
          {open?.mode === "delete" && (
            <ConfirmDelete
              open
              title={`Delete ${open.card.title}?`}
              pending={remove.isPending}
              onClose={close}
              onConfirm={() =>
                remove.mutate(
                  { id: open.card.id, rev: open.card.rev },
                  {
                    onSuccess: close,
                    onError: (e) => {
                      close();
                      fail(e);
                    },
                  },
                )
              }
            >
              <p>The card and its children are removed from the draft.</p>
            </ConfirmDelete>
          )}
        </>
      )}
    </QueryGate>
  );
}
