import { useNavigate, useParams } from "@tanstack/react-router";
import { useRagCollections, useRagGraph } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { Button, Icon, Isolate, List, ListItem } from "@/ui";
import { addressOf, searchOf } from "./address";
import { Anchor } from "./Related";
import "./rag.css";

const DOCUMENTS = 200;

export function CollectionsPage() {
  const navigate = useNavigate();
  const collections = useRagCollections();
  return (
    <QueryGate query={collections} what="The collections did not load">
      {(cols) =>
        cols.length === 0 ? (
          <p className="type-body-large rag-muted rag-pad">There are no collections.</p>
        ) : (
          <List kind="actions" label="Collections">
            {cols.map((c) => {
              const to = `/rag/collections/${encodeURIComponent(c.name)}`;
              return (
                <ListItem
                  key={c.name}
                  href={to}
                  leading={<Icon name="folder" />}
                  supporting={`Search language ${c.ftsLanguage}`}
                  onClick={(e) => {
                    e.preventDefault();
                    void navigate({ href: to });
                  }}
                >
                  <Isolate>{c.name}</Isolate>
                </ListItem>
              );
            })}
          </List>
        )
      }
    </QueryGate>
  );
}

export function CollectionPage() {
  const { collection } = useParams({ strict: false });
  const navigate = useNavigate();
  const cols = useRagCollections();
  const graph = useRagGraph({ collection, limit: DOCUMENTS });
  const col = cols.data?.find((c) => c.name === collection);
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
            <div>
              <Button variant="outlined" onClick={() => void navigate({ href: `/rag/graph${searchOf([["collection", collection]])}` })}>
                Show as graph
              </Button>
            </div>
            <section aria-labelledby="rag-docs-title">
              <h2 id="rag-docs-title" className="type-title-medium">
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
    </>
  );
}
