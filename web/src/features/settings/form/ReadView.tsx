import { useId, useState } from "react";
import type { ReactNode } from "react";
import { stringify } from "yaml";
import { Button } from "@/ui";
import { byPlacement } from "../model/placement";
import { matchesBranch } from "../model/schema";
import type { FieldDesc } from "../model/schema";
import type { Path } from "../model/path";
import { byImportance, getAt, useForm } from "./context";
import { rowTitle } from "./fields";

const SCALAR = new Set(["string", "text", "number", "boolean", "enum", "ref"]);
const set = (v: unknown): boolean => v !== undefined && v !== null;
const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function plain(desc: FieldDesc, v: unknown): ReactNode {
  if (typeof v === "boolean") return v ? "On" : "Off";
  if (desc.kind === "text" && typeof v === "string") return <span className="read__long">{v}</span>;
  if (isObj(v) || Array.isArray(v)) return <code className="read__code">{stringify(v, { lineWidth: 0 }).replace(/\n$/, "")}</code>;
  return String(v);
}

/** The top level fields know their own paths (spec.x, metadata.labels); nested ones are found under their parent. */
const pathOf = (base: Path | undefined, f: FieldDesc): Path => (base ? [...base, f.key] : f.path);

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="prop">
      <dt className="type-body-small">{label}</dt>
      <dd className="type-body-large">{children}</dd>
    </div>
  );
}

/** What is not set, as titles, so it can be listed behind "Not set (n)". */
export function unsetTitles(fields: readonly FieldDesc[], js: unknown, base: Path | undefined, prefix = ""): string[] {
  const out: string[] = [];
  for (const f of fields) {
    const p = pathOf(base, f);
    const v = getAt(js, p);
    if (!set(v)) out.push(prefix + f.title);
    else if (f.kind === "object" && isObj(v) && f.children) out.push(...unsetTitles(f.children, js, p, `${f.title}: `));
  }
  return out;
}

function Group({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  const id = useId();
  return (
    <section className="read__group" aria-labelledby={id}>
      <h3 id={id} className="type-title-medium">
        {title}
        {count !== undefined && <span className="field__count-chip">{count}</span>}
      </h3>
      {children}
    </section>
  );
}

/** One value as a property or a group. Unset values return null. */
function ReadField({ desc, path }: { desc: FieldDesc; path: Path }): ReactNode {
  const f = useForm();
  const v = getAt(f.js, path);
  if (!set(v)) return null;
  switch (desc.kind) {
    case "secretRef": {
      const o = isObj(v) ? v : {};
      const name = typeof o.name === "string" ? o.name : "";
      const key = typeof o.key === "string" ? o.key : "";
      return <Prop label={desc.title}>{name ? `secret ${name}${key ? `, key ${key}` : ""}` : "not set"}</Prop>;
    }
    case "object": {
      if (!isObj(v)) return <Prop label={desc.title}>{plain(desc, v)}</Prop>;
      const kids = desc.children ?? [];
      if (!kids.some((c) => set(v[c.key]))) return <Prop label={desc.title}>{Object.keys(v).length ? "Set" : "On, no options"}</Prop>;
      return (
        <Group title={desc.title}>
          <ReadFields fields={kids} base={path} />
        </Group>
      );
    }
    case "list": {
      const items = Array.isArray(v) ? v : [];
      if (items.length === 0) return <Prop label={desc.title}>None</Prop>;
      const item = desc.item!;
      return (
        <Group title={desc.title} count={items.length}>
          <div className="read__rows">
            {items.map((it, i) => (
              <div key={i} className="read__row">
                {SCALAR.has(item.kind) ? (
                  <span className="type-body-large">{plain(item, it)}</span>
                ) : (
                  <>
                    <span className="type-title-small">{rowTitle(it, `${item.title} ${i + 1}`)}</span>
                    {item.kind === "object" && item.children ? <ReadFields fields={item.children.filter((c) => getAt(f.js, [...path, i, c.key]) !== rowTitle(it, ""))} base={[...path, i]} /> : <ReadField desc={{ ...item, title: "" }} path={[...path, i]} />}
                  </>
                )}
              </div>
            ))}
          </div>
        </Group>
      );
    }
    case "map": {
      const entries = isObj(v) ? Object.entries(v) : [];
      if (entries.length === 0) return <Prop label={desc.title}>None</Prop>;
      return (
        <Group title={desc.title} count={entries.length}>
          <dl className="props read__rows">
            {entries.map(([k, val]) => (
              <div key={k} className="read__row">
                <dt className="type-body-small">{k}</dt>
                <dd className="type-body-large">{plain(desc.item ?? desc, val)}</dd>
              </div>
            ))}
          </dl>
        </Group>
      );
    }
    case "choice": {
      const active = (desc.choices ?? []).find((c) => matchesBranch(c.schema, v));
      return active ? <ReadField desc={{ ...active.field, title: desc.title }} path={path} /> : <Prop label={desc.title}>{plain(desc, v)}</Prop>;
    }
    case "yaml": {
      const text = stringify(v, { lineWidth: 0 }).replace(/\n$/, "");
      return <Prop label={desc.title}>{text === "{}" ? "On, no options" : <code className="read__code">{text}</code>}</Prop>;
    }
    default:
      return desc.title === "" ? <>{plain(desc, v)}</> : <Prop label={desc.title}>{plain(desc, v)}</Prop>;
  }
}

/** Properties first (one list), then the groups. */
function ReadFields({ fields, base }: { fields: readonly FieldDesc[]; base?: Path }) {
  const f = useForm();
  const here = byPlacement(f.kind, byImportance(fields.filter((c) => set(getAt(f.js, pathOf(base, c))))));
  const simple0 = here.filter((c) => SCALAR.has(c.kind) || c.kind === "secretRef" || c.kind === "yaml");
  // apiKeySecret and apiKeySecretKey are one secret reference: show them as one value.
  const keyOfSecret = (c: FieldDesc) => simple0.find((k) => k.key === `${c.key}Key`);
  const isSecretKey = (c: FieldDesc) => here.some((o) => c.key === `${o.key}Key` && /Secret$/.test(o.key));
  const simple = simple0.filter((c) => !isSecretKey(c));
  const groups = here.filter((c) => !simple0.includes(c) && !isSecretKey(c));
  return (
    <>
      {simple.length > 0 && (
        <dl className="props">
          {simple.map((c) => {
            const k = /Secret$/.test(c.key) ? keyOfSecret(c) : undefined;
            if (!k) return <ReadField key={c.key} desc={c} path={pathOf(base, c)} />;
            const name = getAt(f.js, pathOf(base, c));
            const key = getAt(f.js, pathOf(base, k));
            return (
              <Prop key={c.key} label={c.title.replace(/ secret$/i, "")}>
                {`secret ${String(name)}, key ${String(key)}`}
              </Prop>
            );
          })}
        </dl>
      )}
      {groups.map((c) => (
        <ReadField key={c.key} desc={c} path={pathOf(base, c)} />
      ))}
    </>
  );
}

export function ReadView({ js, scalars, containers, meta }: { js: unknown; scalars: FieldDesc[]; containers: FieldDesc[]; meta: FieldDesc[] }) {
  const all = [...scalars, ...containers, ...meta];
  const unset = unsetTitles(all, js, undefined);
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="read">
      <h2 className="visually-hidden">Fields</h2>
      <ReadFields fields={[...scalars, ...containers, ...meta]} />
      {unset.length > 0 && (
        <div className="read__unset">
          <Button variant="text" className="pull" icon={open ? "expand_less" : "expand_more"} aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
            Not set ({unset.length})
          </Button>
          <ul id={id} hidden={!open} className="read__unsetlist type-body-medium">
            {open && unset.map((t) => <li key={t}>{t}</li>)}
          </ul>
        </div>
      )}
    </div>
  );
}

