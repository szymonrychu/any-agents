import { useNavigate } from "@tanstack/react-router";
import { useId, useMemo, useState } from "react";
import { useAgents, useStartSession } from "@/api";
import { Button, Dialog, Select, TextArea, TextField, useSnackbar } from "@/ui";
import { OFFLINE_REASON, useOnline } from "./Connection";
import { useDraft } from "./lib/useDraft";
import "./StartAgentDialog.css";

export interface StartAgentDialogProps {
  open: boolean;
  onClose: () => void;
}

/** "Start an agent": which agent, the first message, and optionally a repository. Full screen on compact windows. */
export function StartAgentDialog({ open, onClose }: StartAgentDialogProps) {
  const agents = useAgents();
  const start = useStartSession();
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const online = useOnline();
  const [agent, setAgent] = useState("");
  const [message, setMessage, clearMessage] = useDraft("start-message");
  const [repository, setRepository] = useState("");
  const [touched, setTouched] = useState(false);
  const formId = useId();

  const options = useMemo(
    () => (agents.data ?? []).map((a) => ({ value: a.name, label: a.ready ? a.name : `${a.name} (not ready)`, disabled: !a.ready })),
    [agents.data],
  );
  const chosen = agent || options.find((o) => !o.disabled)?.value || "";
  const description = agents.data?.find((a) => a.name === chosen)?.description;
  const emptyMessage = message.trim() === "";

  const submit = () => {
    setTouched(true);
    if (emptyMessage || !chosen || !online) return;
    start.mutate(
      { agent: chosen, prompt: message, ...(repository.trim() ? { repository: repository.trim() } : {}) },
      {
        onSuccess: (s) => {
          clearMessage();
          setRepository("");
          setTouched(false);
          onClose();
          snackbar.show({ message: `Started ${s.agent}` });
          // Let the dialog finish closing first: opening the session in the same frame makes WebKit report a resize loop.
          setTimeout(() => void navigate({ to: "/agents/$sessionId", params: { sessionId: s.id } }), 300);
        },
      },
    );
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Start an agent"
      className="start-dialog"
      actions={
        <>
          <Button variant="text" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="filled" disabled={start.isPending || !online} disabledInteractive={!online} onClick={submit} aria-describedby={online ? undefined : `${formId}-why`}>
            {start.isPending ? "Starting" : "Start"}
          </Button>
        </>
      }
    >
      <form
        className="start-form"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {agents.isError ? (
          <p className="type-body-medium" role="alert">
            The list of agents could not be loaded. Close this and try again.
          </p>
        ) : (
          <Select label="Agent" helper={description} value={chosen} onChange={setAgent} options={options} disabled={agents.isLoading} />
        )}
        <TextArea
          label="First message"
          rows={4}
          value={message}
          onChange={(e) => setMessage(e.target.value)}
          error={touched && emptyMessage ? "Write what the agent should do." : undefined}
          helper="Say what you want done and where."
        />
        <TextField
          label="Repository (optional)"
          value={repository}
          onChange={(e) => setRepository(e.target.value)}
          helper="For example example-org/deploy"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
        />
        {start.isError && (
          <p className="type-body-medium start-form__error" role="alert">
            {start.error.message}
          </p>
        )}
        {!online && (
          <p id={`${formId}-why`} className="type-body-medium">
            {OFFLINE_REASON} Starting an agent needs the server. What you typed stays.
          </p>
        )}
      </form>
    </Dialog>
  );
}
