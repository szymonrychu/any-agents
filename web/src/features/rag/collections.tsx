import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useRef, useState } from "react";
import type { ReactNode } from "react";
import { useCreateRagCollection, useDeleteRagCollection, useRagCollections, useRagGraph, useUploadRagDocuments } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { RailDivider, RailQuery } from "@/app/RailLane";
import { Banner, Button, Dialog, Isolate, RailTile, TextField, useSnackbar } from "@/ui";
import { addressOf, searchOf } from "./address";
import { Anchor } from "./Related";
import "./rag.css";

const DOCUMENTS = 200;

export function ConfirmDelete({
  open,
  title,
  children,
  pending,
  onConfirm,
  onClose,
}: {
  open: boolean;
  title: string;
  children: ReactNode;
  pending: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Dialog
      open={open}
      alert
      title={title}
      onClose={onClose}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="filled" onClick={onConfirm} disabled={pending}>
            Delete
          </Button>
        </>
      }
    >
      <div className="type-body-medium">{children}</div>
    </Dialog>
  );
}

function NewCollection({ onClose }: { onClose: () => void }) {
  const create = useCreateRagCollection();
  const [name, setName] = useState("");
  const [embedder, setEmbedder] = useState("default");
  const [language, setLanguage] = useState("");
  return (
    <Dialog
      open
      title="New collection"
      onClose={onClose}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={create.isPending}>
            Cancel
          </Button>
          <Button
            variant="filled"
            disabled={create.isPending || !name.trim() || !embedder.trim()}
            onClick={() =>
              create.mutate(
                {
                  name: name.trim(),
                  embedder: embedder.trim(),
                  ftsLanguage: language.trim() || undefined,
                },
                { onSuccess: onClose },
              )
            }
          >
            Create
          </Button>
        </>
      }
    >
      <div className="rag-page">
        {create.error && (
          <Banner tone="error" title="It was not created">
            {create.error.message}
          </Banner>
        )}
        <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />
        <TextField label="Embedder" value={embedder} onChange={(e) => setEmbedder(e.target.value)} />
        <TextField label="Search language" value={language} onChange={(e) => setLanguage(e.target.value)} />
      </div>
    </Dialog>
  );
}

export function CollectionsLane() {
  const { pathname } = useLocation();
  const collections = useRagCollections();
  const [creating, setCreating] = useState(false);
  const selected = pathname.startsWith("/rag/collections/") ? decodeURIComponent(pathname.split("/")[3] ?? "") : null;
  return (
    <>
      <RailTile label="New" aria-label="New collection" icon="add" onClick={() => setCreating(true)} />
      <RailDivider />
      {creating && <NewCollection onClose={() => setCreating(false)} />}
      <RailQuery query={collections} what="collections">
        {(cols) => cols.map((c) => <RailTile key={c.name} href={`/rag/collections/${encodeURIComponent(c.name)}`} label={c.name} selected={c.name === selected} />)}
      </RailQuery>
    </>
  );
}

export function CollectionPage() {
  const { collection } = useParams({ strict: false });
  const navigate = useNavigate();
  const cols = useRagCollections();
  const graph = useRagGraph({ collection, limit: DOCUMENTS });
  const col = cols.data?.find((c) => c.name === collection);
  const snackbar = useSnackbar();
  const picker = useRef<HTMLInputElement>(null);
  const upload = useUploadRagDocuments(collection ?? "");
  const remove = useDeleteRagCollection();
  const [asking, setAsking] = useState(false);
  const fail = (e: Error) => snackbar.show({ message: e.message });
  const send = (files: FileList | null) => {
    if (!files?.length) return;
    upload.mutate([...files], {
      onSuccess: () => void navigate({ href: "/rag/jobs?status=queued" }),
      onError: fail,
    });
  };
  const confirm = () =>
    remove.mutate(collection ?? "", {
      onSuccess: () => {
        snackbar.show({ message: "Collection deleted" });
        void navigate({ href: "/rag/collections" });
      },
      onError: (e) => {
        setAsking(false);
        fail(e);
      },
    });
  return (
    <>
      <PaneHeader title={collection ?? "Collection"} subtitle="Collection" />
      <QueryGate query={graph} what="The documents did not load">
        {(g) => (
          <div className="rag-detail" data-testid="rag-collection">
            {col && (
              <dl className="rag-facts type-body-medium" aria-label="Details">
                <div className="rag-fact">
                  <dt>Search language</dt>
                  <dd>{col.ftsLanguage}</dd>
                </div>
                <div className="rag-fact">
                  <dt>Created</dt>
                  <dd>{col.createdAt}</dd>
                </div>
              </dl>
            )}
            <div className="rag-pager">
              <Button
                variant="outlined"
                onClick={() =>
                  void navigate({
                    href: `/rag${searchOf([["collection", collection]])}`,
                  })
                }
              >
                Show as graph
              </Button>
              <Button variant="tonal" icon="upload" onClick={() => picker.current?.click()} disabled={upload.isPending}>
                Upload documents
              </Button>
              <Button variant="outlined" icon="delete" onClick={() => setAsking(true)}>
                Delete collection
              </Button>
              <input
                ref={picker}
                type="file"
                multiple
                aria-label="Upload documents"
                className="visually-hidden"
                tabIndex={-1}
                onChange={(e) => {
                  send(e.target.files);
                  e.target.value = "";
                }}
              />
            </div>
            <section aria-labelledby="rag-docs-title">
              <h2 id="rag-docs-title" className="type-title-small">
                Most linked documents
              </h2>
              <ul className="rag-related" aria-label="Documents">
                {g.nodes
                  .filter((n) => n.kind === "document")
                  .sort((a, b) => b.degree - a.degree || (a.path < b.path ? -1 : 1))
                  .map((n) => (
                    <li key={n.id} className="type-body-medium">
                      <Anchor to={addressOf(n)}>
                        <Isolate>{n.path}</Isolate>
                      </Anchor>{" "}
                      <span className="rag-muted">{`${n.degree} links`}</span>
                    </li>
                  ))}
              </ul>
            </section>
          </div>
        )}
      </QueryGate>
      <ConfirmDelete open={asking} title={`Delete ${collection}?`} pending={remove.isPending} onConfirm={confirm} onClose={() => setAsking(false)}>
        <p>Every document in it is deleted with it.</p>
      </ConfirmDelete>
    </>
  );
}
