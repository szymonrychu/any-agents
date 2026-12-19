import { useState } from "react";
import { useCreateSpec, useUpdateSpec } from "@/api";
import type { SpecSummary } from "@/api";
import { Button, Dialog, TextField, useSnackbar } from "@/ui";
import "./specifications.css";

const labelsOf = (text: string) =>
  text
    .split(",")
    .map((l) => l.trim())
    .filter(Boolean);

export function SpecFormDialog({ open, onClose, spec }: { open: boolean; onClose: () => void; spec?: SpecSummary }) {
  const snackbar = useSnackbar();
  const create = useCreateSpec();
  const update = useUpdateSpec();
  const [name, setName] = useState(spec?.name ?? "");
  const [title, setTitle] = useState(spec?.title ?? "");
  const [labels, setLabels] = useState(spec?.labels.join(", ") ?? "");
  const [externalRef, setExternalRef] = useState(spec?.externalRef ?? "");
  const pending = create.isPending || update.isPending;
  const done = () => {
    if (!spec) {
      setName("");
      setTitle("");
      setLabels("");
      setExternalRef("");
    }
    onClose();
  };
  const fail = (e: Error) => snackbar.show({ message: e.message });
  const submit = () =>
    spec
      ? update.mutate({ name: spec.name, patch: { title: title.trim(), labels: labelsOf(labels) } }, { onSuccess: done, onError: fail })
      : create.mutate({ name: name.trim(), title: title.trim(), labels: labelsOf(labels), externalRef: externalRef.trim() }, { onSuccess: done, onError: fail });
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={spec ? `Edit ${spec.name}` : "New specification"}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="filled" onClick={submit} disabled={pending || title.trim() === "" || (!spec && name.trim() === "")}>
            {spec ? "Save specification" : "Create specification"}
          </Button>
        </>
      }
    >
      <div className="spc-form">
        {!spec && <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />}
        <TextField label="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
        <TextField label="Labels" value={labels} onChange={(e) => setLabels(e.target.value)} />
        {!spec && <TextField label="External ref" value={externalRef} onChange={(e) => setExternalRef(e.target.value)} />}
      </div>
    </Dialog>
  );
}
