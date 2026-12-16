import { Button, Dialog, useSnackbar } from "@/ui";
import { copyText } from "../triggers/copy";

export interface SecretDialogProps {
  /** The secret, or null while there is none to show. It lives in this component's props only. */
  secret: string | null;
  title: string;
  onDone: () => void;
}

/** Shows a new secret one time, with a copy button and the sentence that it will not be shown again. */
export function SecretDialog({ secret, title, onDone }: SecretDialogProps) {
  const snackbar = useSnackbar();
  return (
    <Dialog
      open={secret !== null}
      alert
      title={title}
      onClose={onDone}
      actions={
        <Button variant="filled" onClick={onDone}>
          Done
        </Button>
      }
    >
      <div className="trg-secret">
        <p className="type-body-large">Copy the secret now. It will not be shown again.</p>
        <code className="trg-secret__value type-body-large" data-testid="secret-value">
          {secret ?? ""}
        </code>
        <div>
          <Button
            variant="tonal"
            icon="content_copy"
            onClick={() =>
              void copyText(secret ?? "").then((ok) =>
                snackbar.show({ message: ok ? "Secret copied" : "Could not copy. Select the secret and copy it by hand." }),
              )
            }
          >
            Copy secret
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
