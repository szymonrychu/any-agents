import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { keys, useConfigObject, useConfigObjects, useSaveConfigObject } from "@/api";
import type { Plugin } from "@/api";
import { Banner, Button, Checkbox, Dialog, Select, useSnackbar } from "@/ui";
import { bundleOf } from "../settings/form/PluginsWidget";
import { appendAt } from "../settings/model/doc";

const KIND = "agenttemplates";

export function AddToTemplate({ plugin, open, onClose }: { plugin: Plugin; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const snackbar = useSnackbar();
  const templates = (useConfigObjects(KIND).data ?? []).filter((t) => t.managedBy.writable);
  const [chosen, setChosen] = useState("");
  const [skills, setSkills] = useState<string[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const target = templates.find((t) => `${t.namespace}/${t.name}` === chosen);
  const object = useConfigObject(KIND, target?.namespace, target?.name);
  const save = useSaveConfigObject(KIND, target?.namespace ?? "", target?.name ?? "");

  const submit = async () => {
    if (!target || !object.data) return;
    setProblem(null);
    try {
      const yaml = appendAt(object.data.yaml, ["spec", "plugins"], bundleOf(plugin, skills));
      const r = await save.mutateAsync({ yaml, resourceVersion: object.data.resourceVersion });
      if (!r.ok) {
        setProblem(r.fieldErrors.map((e) => `${e.path}: ${e.message}`).join(". "));
        return;
      }
      void qc.invalidateQueries({ queryKey: keys.pluginUsage(plugin.id) });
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
          <Button variant="filled" disabled={!object.data || skills.length === 0 || save.isPending} onClick={() => void submit()}>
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
      {plugin.skills.map((s) => (
        <Checkbox key={s} label={s} checked={skills.includes(s)} onChange={(on) => setSkills(plugin.skills.filter((x) => (x === s ? on : skills.includes(x))))} />
      ))}
    </Dialog>
  );
}
