import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import type { ReactNode } from "react";
import { keys, useConfigObject, useConfigObjects, useSaveConfigObject } from "@/api";
import type { Plugin } from "@/api";
import { Banner, Button, Checkbox, Dialog, Select, useSnackbar } from "@/ui";
import { bundleOf } from "../settings/form/PluginsWidget";
import { appendAt, valueAt } from "../settings/model/doc";

const KIND = "agenttemplates";

export interface AddToTemplateDialogProps<T> {
  open: boolean;
  onClose: () => void;
  field: "skills" | "plugins";
  values: T[];
  same?: (existing: unknown, value: T) => boolean;
  onSaved?: () => void;
  children?: ReactNode;
}

export function AddToTemplateDialog<T>({ open, onClose, field, values, same, onSaved, children }: AddToTemplateDialogProps<T>) {
  const snackbar = useSnackbar();
  const templates = (useConfigObjects(KIND).data ?? []).filter((t) => t.managedBy.writable);
  const [chosen, setChosen] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const target = templates.find((t) => `${t.namespace}/${t.name}` === chosen);
  const object = useConfigObject(KIND, target?.namespace, target?.name);
  const save = useSaveConfigObject(KIND, target?.namespace ?? "", target?.name ?? "");

  const submit = async () => {
    if (!target || !object.data) return;
    setProblem(null);
    try {
      const path = ["spec", field];
      const present = valueAt(object.data.yaml, path);
      const fresh = values.filter((v) => !(same && Array.isArray(present) && present.some((x) => same(x, v))));
      const yaml = fresh.reduce<string>((text, v) => appendAt(text, path, v), object.data.yaml);
      const r = await save.mutateAsync({ yaml, resourceVersion: object.data.resourceVersion });
      if (!r.ok) {
        setProblem(r.fieldErrors.map((e) => `${e.path}: ${e.message}`).join(". "));
        return;
      }
      onSaved?.();
      snackbar.show({ message: `Added to ${target.name}` });
      onClose();
    } catch (e) {
      setProblem(e instanceof Error ? e.message : "Something went wrong.");
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Add to template"
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="filled" disabled={!object.data || values.length === 0 || save.isPending} onClick={() => void submit()}>
            Add
          </Button>
        </>
      }
    >
      {problem && (
        <Banner tone="error" title="It was not added">
          {problem}
        </Banner>
      )}
      <Select label="Template" value={chosen} onChange={setChosen} options={templates.map((t) => ({ value: `${t.namespace}/${t.name}`, label: t.name }))} helper="Only templates this console may change are listed." />
      {children}
    </Dialog>
  );
}

export function AddToTemplate({ plugin, open, onClose }: { plugin: Plugin; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const [skills, setSkills] = useState<string[]>([]);
  return (
    <AddToTemplateDialog
      open={open}
      onClose={onClose}
      field="plugins"
      values={skills.length === 0 ? [] : [bundleOf(plugin, skills)]}
      onSaved={() => void qc.invalidateQueries({ queryKey: keys.pluginUsage(plugin.id) })}
    >
      {plugin.skills.map((s) => (
        <Checkbox key={s} label={s} checked={skills.includes(s)} onChange={(on) => setSkills(plugin.skills.filter((x) => (x === s ? on : skills.includes(x))))} />
      ))}
    </AddToTemplateDialog>
  );
}
