import { Outlet, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useState } from "react";
import { isApiError, useAddPlugin, useCan, useDeletePlugin, usePlugin, usePlugins, usePluginUsage, useScanPlugin } from "@/api";
import type { Plugin, PluginSource } from "@/api";
import { ListDetail } from "@/app/ListDetail";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { isBelow } from "@/app/useChildSelected";
import { Banner, Button, Dialog, IconButton, Icon, Isolate, List, ListItem, TextField, useSnackbar } from "@/ui";
import { AddToTemplate } from "./AddToTemplate";
import "./plugins.css";

const BASE = "/plugins";

export default function Plugins() {
  const q = usePlugins();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const canAdd = useCan("plugin_add");
  const [adding, setAdding] = useState(false);
  const [round, setRound] = useState(0);
  const selected = isBelow(pathname, BASE) ? decodeURIComponent(pathname.slice(BASE.length + 1).split("/")[0] ?? "") : null;
  return (
    <>
      <ListDetail
        hasSelection={selected !== null}
        backTo={BASE}
        listLabel="Plugins list"
        placeholder={<p className="type-body-medium">Pick a plugin to see its skills and what uses it.</p>}
        detail={<Outlet />}
        list={
          <div className="list-pane">
            <PaneHeader
              title="Plugins"
              actions={
                canAdd && (
                  <Button variant="tonal" icon="add" aria-label="Add plugin" onClick={() => setAdding(true)}>
                    Add
                  </Button>
                )
              }
            />
            <QueryGate query={q} what="The plugins did not load">
              {(plugins) =>
                plugins.length === 0 ? (
                  <p className="type-body-medium plg-muted plg-detail">No plugins yet. A plugin is a Claude plugin package in a public GitHub repository; add one to pick its skills in an agent template.</p>
                ) : (
                  <List kind="actions" label="Plugins">
                    {plugins.map((p) => {
                      const to = `${BASE}/${encodeURIComponent(p.id)}`;
                      return (
                        <ListItem
                          key={p.id}
                          href={to}
                          selected={p.id === selected}
                          leading={<Icon name="extension" />}
                          supporting={`${p.skills.length} ${p.skills.length === 1 ? "skill" : "skills"}`}
                          onClick={(e) => {
                            e.preventDefault();
                            void navigate({ to });
                          }}
                        >
                          <Isolate>{p.name}</Isolate>
                        </ListItem>
                      );
                    })}
                  </List>
                )
              }
            </QueryGate>
          </div>
        }
      />
      <AddPlugin
        key={round}
        open={adding}
        onClose={() => {
          setAdding(false);
          setRound((r) => r + 1);
        }}
        onAdded={(p) => {
          setAdding(false);
          setRound((r) => r + 1);
          void navigate({ to: `${BASE}/${encodeURIComponent(p.id)}` });
        }}
      />
    </>
  );
}

const reason = (e: unknown, fallback: string): string => (isApiError(e) && e.code === "conflict" ? "This plugin is already in the catalogue." : e instanceof Error ? e.message : fallback);

function AddPlugin({ open, onClose, onAdded }: { open: boolean; onClose: () => void; onAdded: (p: Plugin) => void }) {
  const [source, setSource] = useState<PluginSource>({ repo: "", ref: "main", path: "" });
  const scan = useScanPlugin();
  const add = useAddPlugin();
  const set = (patch: Partial<PluginSource>) => {
    scan.reset();
    add.reset();
    setSource((s) => ({ ...s, ...patch }));
  };
  const found = scan.data;
  const error = add.error ?? scan.error;
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Add plugin"
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="filled" disabled={!found || add.isPending} onClick={() => add.mutate(source, { onSuccess: onAdded })}>
            Add to catalogue
          </Button>
        </>
      }
    >
      <form
        className="plg-scan"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          scan.mutate(source);
        }}
      >
        {error && (
          <Banner tone="error" title="Could not do that">
            {reason(error, "Something went wrong.")}
          </Banner>
        )}
        <TextField label="Repository" value={source.repo} onChange={(e) => set({ repo: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="The https address of a public GitHub repository." />
        <TextField label="Ref" value={source.ref} onChange={(e) => set({ ref: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="A branch, tag or commit. It is pinned to the commit it names now." />
        <TextField label="Path" value={source.path} onChange={(e) => set({ path: e.target.value })} autoComplete="off" autoCapitalize="off" spellCheck={false} helper="The plugin's directory in the repository. Leave empty for the root." />
        <div>
          <Button variant="tonal" icon="search" disabled={scan.isPending || source.repo.trim() === "" || source.ref.trim() === ""} onClick={() => scan.mutate(source)}>
            Scan
          </Button>
        </div>
        {found && (
          <div data-testid="scan-result">
            <p className="type-title-small">
              <Isolate>{found.name}</Isolate>
            </p>
            <p className="type-body-medium plg-muted">
              <Isolate>{found.description}</Isolate>
            </p>
            <p className="type-body-medium plg-mono">{found.commit}</p>
            <ul className="plg-skills type-body-medium" aria-label="Skills found">
              {found.skills.map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ul>
          </div>
        )}
      </form>
    </Dialog>
  );
}

export function PluginDetail() {
  const { id } = useParams({ strict: false });
  const q = usePlugin(id);
  if (q.data) return <PluginBody key={q.data.id} p={q.data} />;
  return (
    <>
      <PaneHeader title="Plugin" />
      <QueryGate query={q} what="The plugin did not load">
        {() => null}
      </QueryGate>
    </>
  );
}

function PluginBody({ p }: { p: Plugin }) {
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const canDelete = useCan("plugin_delete");
  const usage = usePluginUsage(p.id);
  const del = useDeletePlugin(p.id);
  const canTemplate = useCan("resource_apply");
  const [asking, setAsking] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [round, setRound] = useState(0);
  const users = usage.data ? [...usage.data.templates.map((r) => ({ ...r, what: "template" })), ...usage.data.agents.map((r) => ({ ...r, what: "agent" }))] : [];

  const close = () => {
    setAsking(false);
    del.reset();
  };
  const remove = () =>
    del.mutate(undefined, {
      onSuccess: () => {
        snackbar.show({ message: "Plugin removed from the catalogue" });
        void navigate({ to: BASE });
      },
    });

  return (
    <>
      <PaneHeader
        title={p.name}
        actions={
          <>
            {canTemplate && (
              <Button variant="tonal" icon="add" onClick={() => setPlacing(true)}>
                Add to template
              </Button>
            )}
            {canDelete && <IconButton icon="delete" label="Delete plugin" onClick={() => setAsking(true)} />}
          </>
        }
      />
      <div className="plg-detail">
        <p className="type-body-medium">
          <Isolate>{p.description}</Isolate>
        </p>
        <dl className="plg-facts type-body-medium">
          <dt>Repository</dt>
          <dd>{p.repo}</dd>
          <dt>Ref</dt>
          <dd>{p.ref}</dd>
          <dt>Commit</dt>
          <dd className="plg-mono">{p.commit}</dd>
          {p.path && (
            <>
              <dt>Path</dt>
              <dd>{p.path}</dd>
            </>
          )}
          <dt>Added by</dt>
          <dd>{p.addedBy}</dd>
        </dl>
        <section aria-labelledby="plg-skills">
          <h2 id="plg-skills" className="type-title-small">
            Skills ({p.skills.length})
          </h2>
          <ul className="plg-skills type-body-medium" data-testid="plugin-skills">
            {p.skills.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
        </section>
        <section aria-labelledby="plg-used" data-testid="plugin-used-by">
          <h2 id="plg-used" className="type-title-small">
            Used by
          </h2>
          {usage.isError && <p className="type-body-medium">Could not load what uses it. {usage.error.message}</p>}
          {usage.data && users.length === 0 && <p className="type-body-medium plg-muted">No template or agent uses this plugin.</p>}
          {users.length > 0 && (
            <ul className="type-body-medium">
              {users.map((u) => (
                <li key={`${u.kind}/${u.namespace ?? ""}/${u.name}`}>
                  <Isolate>{u.name}</Isolate> ({u.what})
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
      <AddToTemplate
        key={round}
        plugin={p}
        open={placing}
        onClose={() => {
          setPlacing(false);
          setRound((r) => r + 1);
        }}
      />
      <Dialog
        open={asking}
        alert
        title={`Delete ${p.name}?`}
        onClose={close}
        actions={
          <>
            <Button variant="text" onClick={close} disabled={del.isPending}>
              Cancel
            </Button>
            <Button variant="filled" onClick={remove} disabled={del.isPending}>
              Delete
            </Button>
          </>
        }
      >
        <div className="type-body-medium">
          {del.error && (
            <Banner tone="error" title="It was not removed">
              {del.error.message}
            </Banner>
          )}
          <p>Removing it from the catalogue changes nothing in the templates and agents that already pin it. It is refused while any of them does.</p>
        </div>
      </Dialog>
    </>
  );
}
