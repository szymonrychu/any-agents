import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useRagChunk, useRagDocument, useRagLinks } from "@/api";
import type { RagLink, RagRef } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Icon, Isolate, List, ListItem } from "@/ui";
import "./rag.css";

export const addressOf = (r: RagRef): string => `/rag/${encodeURIComponent(r.collection)}/${r.path.split("/").map(encodeURIComponent).join("/")}`;

export function rowOf(l: RagLink, self: RagRef): { other: RagRef; relation: string } {
  const outgoing = l.from.collection === self.collection && l.from.path === self.path;
  return { other: outgoing ? l.to : l.from, relation: outgoing ? l.relation : `linked from, ${l.relation}` };
}

export default function RagDocumentPage() {
  const { collection, _splat } = useParams({ strict: false });
  const chunk = new URLSearchParams(useLocation().searchStr).get("chunk") ?? undefined;
  const doc = useRagDocument(collection, _splat);
  const links = useRagLinks(collection, _splat);
  const hit = useRagChunk(chunk);
  const navigate = useNavigate();
  return (
    <>
      <PaneHeader title={_splat ?? "Document"} subtitle={collection} />
      <QueryGate query={doc} what="The document did not load">
        {(d) => (
          <div className="rag-detail">
            {hit.data && (
              <blockquote className="rag-hit type-body-medium" data-testid="rag-hit">
                <Isolate>{hit.data.text}</Isolate>
              </blockquote>
            )}
            <div data-testid="rag-document">
              <Markdown text={d.content} />
            </div>
            {Object.keys(d.meta).length > 0 && (
              <dl className="rag-facts type-body-medium" data-testid="rag-meta">
                {Object.entries(d.meta).map(([k, v]) => (
                  <div key={k} className="rag-fact">
                    <dt>{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
            )}
            <section aria-labelledby="rag-links-title">
              <h2 id="rag-links-title" className="type-title-medium">
                Links
              </h2>
              {links.isError && <p className="type-body-medium">Could not load the links. {links.error.message}</p>}
              <div data-testid="rag-links">
                {(links.data ?? []).length === 0 && links.isSuccess ? (
                  <p className="type-body-medium rag-muted">No links.</p>
                ) : (
                  <List kind="actions" label="Links">
                    {(links.data ?? []).map((l) => {
                      const { other, relation } = rowOf(l, { collection: d.collection, path: d.path } satisfies RagRef);
                      const to = addressOf(other);
                      return (
                        <ListItem
                          key={`${l.from.collection}/${l.from.path}>${l.to.collection}/${l.to.path}>${l.relation}`}
                          href={to}
                          leading={<Icon name="description" />}
                          supporting={`${relation}, ${other.collection}`}
                          onClick={(e) => {
                            e.preventDefault();
                            void navigate({ to });
                          }}
                        >
                          <Isolate>{other.path}</Isolate>
                        </ListItem>
                      );
                    })}
                  </List>
                )}
              </div>
            </section>
          </div>
        )}
      </QueryGate>
    </>
  );
}
