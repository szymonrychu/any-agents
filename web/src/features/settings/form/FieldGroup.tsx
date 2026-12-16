import { useId, useState } from "react";
import { Button } from "@/ui";
import type { FieldDesc } from "../model/schema";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import { byImportance, isPresent, useForm } from "./context";
import {
  BooleanWidget,
  ChoiceWidget,
  EnumWidget,
  FieldMeta,
  ListWidget,
  LongTextWidget,
  MapWidget,
  NumberWidget,
  RefWidget,
  SecretRefWidget,
  TextWidget,
  YamlBlockWidget,
  useProblems,
} from "./fields";
import { useFullScreen } from "./longText";

export function FieldView({ desc, path, bare = false }: { desc: FieldDesc; path: Path; bare?: boolean }) {
  const full = useFullScreen();
  switch (desc.kind) {
    case "string":
      return <TextWidget desc={desc} path={path} />;
    case "text":
      return <LongTextWidget desc={desc} path={path} onFullScreen={full} />;
    case "number":
      return <NumberWidget desc={desc} path={path} />;
    case "boolean":
      return <BooleanWidget desc={desc} path={path} />;
    case "enum":
      return <EnumWidget desc={desc} path={path} />;
    case "ref":
      return <RefWidget desc={desc} path={path} />;
    case "secretRef":
      return <SecretRefWidget desc={desc} path={path} />;
    case "list":
      return <ListWidget desc={desc} path={path} />;
    case "map":
      return <MapWidget desc={desc} path={path} />;
    case "choice":
      return <ChoiceWidget desc={desc} path={path} />;
    case "yaml":
      return <YamlBlockWidget desc={desc} path={path} />;
    case "object":
      return <ObjectWidget desc={desc} path={path} bare={bare} />;
  }
}

export function ObjectWidget({ desc, path, bare }: { desc: FieldDesc; path: Path; bare: boolean }) {
  const heading = useId();
  const errors = useProblems(path);
  const body = <FieldGroup fields={desc.children ?? []} base={path} />;
  if (bare) return <div className="field__nested">{body}</div>;
  return (
    <section className="field field--object" data-field={pathText(path)} aria-labelledby={heading}>
      <h3 id={heading} className="field__legend type-title-medium">
        {desc.title}
      </h3>
      <FieldMeta desc={desc} path={path} errors={errors} showErrors />
      <div className="field__nested">{body}</div>
    </section>
  );
}

/** Fields of one object: the ones that matter first, the others behind "More fields (n)". The split is made once, so nothing jumps while typing. */
export function FieldGroup({ fields, base }: { fields: FieldDesc[]; base: Path }) {
  const f = useForm();
  const [split] = useState(() => {
    const basic = fields.filter((c) => c.required || isPresent(f.js, [...base, c.key]));
    return { basic: new Set(basic.map((c) => c.key)) };
  });
  const basic = byImportance(fields.filter((c) => split.basic.has(c.key)));
  const more = fields.filter((c) => !split.basic.has(c.key));
  return (
    <>
      {basic.map((c) => (
        <FieldView key={c.key} desc={c} path={[...base, c.key]} />
      ))}
      <MoreFields count={more.length}>
        {more.map((c) => (
          <FieldView key={c.key} desc={c} path={[...base, c.key]} />
        ))}
      </MoreFields>
    </>
  );
}

export function MoreFields({ count, children }: { count: number; children: React.ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  if (count === 0) return null;
  return (
    <div className="more">
      <Button variant="text" className="pull" icon={open ? "expand_less" : "expand_more"} aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        More fields ({count})
      </Button>
      <div id={id} hidden={!open} className="more__body">
        {open && children}
      </div>
    </div>
  );
}
