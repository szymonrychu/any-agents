import { sameEntry } from "@/api";
import type { SkillEntry } from "@/api";
import { AddToTemplateDialog } from "../plugins/AddToTemplate";

export function AddToTemplate({ entries, open, onClose }: { entries: SkillEntry[]; open: boolean; onClose: () => void }) {
  return (
    <AddToTemplateDialog open={open} onClose={onClose} field="skills" values={entries} same={sameEntry}>
      <p className="type-body-medium">{entries.length === 1 ? `Adds ${entries[0]?.name}.` : `Adds ${entries.length} skills.`}</p>
    </AddToTemplateDialog>
  );
}
