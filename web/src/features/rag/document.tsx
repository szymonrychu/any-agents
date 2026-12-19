import { useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useRagDocument } from "@/api";
import type { RagRef, RagRelated } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Markdown } from "@/features/agents/Markdown";
import { Icon, Isolate, List, ListItem } from "@/ui";
import "./rag.css";

export const addressOf = (r: RagRef): string => `/rag/${encodeURIComponent(r.collection)}/${r.path.split("/").map(encodeURIComponent).join("/")}`;

export const rowOf = (r: RagRelated): { other: RagRef; relation: string } => ({
  other: { collection: r.collection, path: r.path },
  relation: r.out ? r.relation : `linked from, ${r.relation}`,
});

export default function RagDocumentPage() {
  const { collection, _splat } = useParams({ strict: false });
  const chunk = new URLSearchParams(useLocation().searchStr).get("chunk") ?? undefined;
  const doc = useRagDocument(collection, _splat, chunk);
  const navigate = useNavigate();
  return (
    <>
      <PaneHeader title={_splat ?? "Document"} subtitle={collection} />
      <QueryGate query={doc} what="The document did not load">
        {(d) => (
          <div className="rag-detail">
            {d.chunk && (
              <blockquote className="rag-hit type-body-medium" data-testid="rag-hit">
                <Isolate>{d.chunk.text}</Isolate>
              </blockquote>
            )}
            <div data-testid="rag-document">
              <Markdown text={d.lines.map((l) => l.text).join("\n")} />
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
              <div data-testid="rag-links">
                {[...d.out, ...d.in].length === 0 ? (
                  <p className="type-body-medium rag-muted">No links.</p>
                ) : (
                  <List kind="actions" label="Links">
                    {[...d.out, ...d.in].map((l) => {
                      const { other, relation } = rowOf(l);
                      const to = addressOf(other);
                      return (
                        <ListItem
                          key={`${l.out}/${l.collection}/${l.path}/${l.relation}`}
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
