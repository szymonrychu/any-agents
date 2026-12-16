import { MODULE_TEXT } from "@/app/config";
import { Page } from "@/app/Page";
import { useSystem } from "@/api";
import { Button } from "@/ui";

/** A placeholder for a module: its name, one sentence, and a link to its tool when the system description has one. */
export function ModulePlaceholder({ id }: { id: keyof typeof MODULE_TEXT }) {
  const { name, sentence } = MODULE_TEXT[id];
  const url = useSystem().data?.modules.find((m) => m.id === id)?.url;
  return (
    <Page title={name}>
      <p className="type-body-large">{sentence}</p>
      <p className="type-body-medium">This part is not in any-agents yet.{url ? " It still works where it lives today." : ""}</p>
      {url ? (
        <div className="page__actions">
          <Button variant="tonal" icon="open_in_new" href={url} target="_blank" rel="noopener noreferrer">
            Open {name} in the current tool
          </Button>
        </div>
      ) : null}
    </Page>
  );
}
