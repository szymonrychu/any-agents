import { useMemo, useState } from "react";
import type { ConfigCrd, ExposedSecret } from "@/api";
import { Banner, Button } from "@/ui";
import { complexPaths, describeField, describeObject, unknownPaths } from "../model/schema";
import type { FieldDesc } from "../model/schema";
import { rootSchema } from "../model/schema";
import { pathText } from "../model/path";
import type { Path } from "../model/path";
import type { ParseProblem } from "../model/doc";
import { FormCtx, byImportance, isPresent, useForm } from "./context";
import { shownByDefault } from "../model/placement";
import { ReadView } from "./ReadView";
import type { FormOps } from "./context";
import { FieldView, MoreFields } from "./FieldGroup";
import { FullScreenTextHost } from "./longText";

const SCALAR = new Set(["string", "text", "number", "boolean", "enum", "ref"]);

function metadataFields(): FieldDesc[] {
  const label = { type: "object", description: "Free-form tags other tools select on.", additionalProperties: { type: "string" } };
  const note = { type: "object", description: "Free-form notes that tools and people leave on the object.", additionalProperties: { type: "string" } };
  return [describeField("labels", label, ["metadata", "labels"], false), describeField("annotations", note, ["metadata", "annotations"], false)];
}

export interface FormViewProps {
  crd: ConfigCrd;
  js: unknown;
  ops: FormOps;
  problems: ReadonlyMap<string, readonly string[]>;
  readOnly: boolean;
  refNames: (kind: string) => string[];
  namespace: string;
  secretShapes: (namespace: string) => ExposedSecret[];
  syntax: ParseProblem[];
  onShowInYaml: (path: Path | { offset: number }) => void;
}

export function FormView({ crd, js, ops, problems, readOnly, refNames, namespace, secretShapes, syntax, onShowInYaml }: FormViewProps) {
  const fields = useMemo(() => describeObject(crd.schema.spec, ["spec"]), [crd]);
  const meta = useMemo(() => metadataFields(), []);
  const notInForm = useMemo(() => {
    const unknown = unknownPaths(js, rootSchema(crd.schema.spec)).map((p) => ({ path: p, why: "not in the schema" }));
    const complex = complexPaths(js, fields).map((p) => ({ path: p, why: "shown as YAML" }));
    return [...unknown, ...complex];
  }, [js, crd, fields]);

  if (syntax.length > 0) {
    const first = syntax[0]!;
    return (
      <div className="form-broken">
        <Banner {...{ role: "note" }} tone="error" title="The YAML cannot be read" actions={<Button variant="text" onClick={() => onShowInYaml({ offset: first.from })}>Show in YAML</Button>}>
          Line {first.line}: {first.message}. The form is off until this is fixed, so it never shows old values.
        </Banner>
      </div>
    );
  }

  const scalars = fields.filter((f) => SCALAR.has(f.kind));
  const containers = fields.filter((f) => !SCALAR.has(f.kind));
  return (
    <FormCtx value={{ kind: crd.kind, js, ops, problems, readOnly, refNames, namespace, secretShapes, showInYaml: onShowInYaml }}>
      <FullScreenTextHost>
        {readOnly ? <ReadView js={js} scalars={byImportance(scalars)} containers={containers} meta={meta} /> : <TopLevel js={js} scalars={scalars} containers={containers} meta={meta} />}
        {notInForm.length > 0 && (
          <section className="notinform" aria-labelledby="notinform-h">
            <h2 id="notinform-h" className="type-title-small">
              Not in this form: {notInForm.length} {notInForm.length === 1 ? "field" : "fields"}
            </h2>
            <p className="type-body-small">These stay in the YAML exactly as they are. Nothing is dropped.</p>
            <ul className="notinform__list">
              {notInForm.map((n) => (
                <li key={pathText(n.path)}>
                  <code>{pathText(n.path)}</code> <span className="type-body-small">({n.why})</span>{" "}
                  <Button variant="text" size="small" onClick={() => onShowInYaml(n.path)}>
                    Show in YAML
                  </Button>
                </li>
              ))}
            </ul>
          </section>
        )}
      </FullScreenTextHost>
    </FormCtx>
  );
}


/** The top level groups by the top level keys of spec. What is set or required comes first, the rest is behind "More fields". */
function TopLevel({ js, scalars, containers, meta }: { js: unknown; scalars: FieldDesc[]; containers: FieldDesc[]; meta: FieldDesc[] }) {
  const { kind } = useForm();
  const shown = (f: FieldDesc) => shownByDefault(kind, f.path, f.required || isPresent(js, f.path));
  const [split] = useState(() => ({
    general: scalars.filter(shown).map((f) => f.key),
    sections: containers.filter(shown).map((f) => f.key),
    meta: meta.filter((f) => shownByDefault(kind, f.path, isPresent(js, f.path))).map((f) => f.key),
  }));
  const general = byImportance(scalars.filter((f) => split.general.includes(f.key)));
  const sections = containers.filter((f) => split.sections.includes(f.key));
  const metaShown = meta.filter((f) => split.meta.includes(f.key));
  const rest = [...scalars.filter((f) => !split.general.includes(f.key)), ...containers.filter((f) => !split.sections.includes(f.key)), ...meta.filter((f) => !split.meta.includes(f.key))];
  return (
    <div className="form">
      <h2 className="visually-hidden">Fields</h2>
      {general.length > 0 && (
        <div className="form__group" role="group" aria-label="General">
          {general.map((f) => (
            <FieldView key={f.key} desc={f} path={f.path} />
          ))}
        </div>
      )}
      {sections.map((f) => (
        <div key={f.key} className="form__group" role="group" aria-label={f.title}>
          <FieldView desc={f} path={f.path} />
        </div>
      ))}
      {metaShown.map((f) => (
        <div key={f.key} className="form__group" role="group" aria-label={f.title}>
          <FieldView desc={f} path={f.path} />
        </div>
      ))}
      <MoreFields count={rest.length}>
        {rest.map((f) => (
          <FieldView key={f.key} desc={f} path={f.path} />
        ))}
      </MoreFields>
    </div>
  );
}
