import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useCreateSkill, useSkillCategories } from "@/api";
import { Button, Dialog, Select, TextArea, TextField, useSnackbar } from "@/ui";
import "./skills.css";

export function NewSkillDialog({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const navigate = useNavigate();
  const snackbar = useSnackbar();
  const create = useCreateSkill();
  const categories = useSkillCategories().data ?? [];
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [trigger, setTrigger] = useState("");
  const [picked, setPicked] = useState("");
  const [markdown, setMarkdown] = useState("");
  const category = picked || categories[0]?.name || "";
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="New skill"
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={create.isPending}>
            Cancel
          </Button>
          <Button
            variant="filled"
            disabled={
              create.isPending ||
              name.trim() === "" ||
              description.trim() === "" ||
              category === ""
            }
            onClick={() =>
              create.mutate(
                {
                  name: name.trim(),
                  description: description.trim(),
                  trigger: trigger.trim(),
                  category,
                  markdown,
                },
                {
                  onSuccess: () => {
                    onClose();
                    void navigate({
                      to: `/skills/${encodeURIComponent(name.trim())}`,
                    });
                  },
                  onError: (e) => snackbar.show({ message: e.message }),
                },
              )
            }
          >
            Create skill
          </Button>
        </>
      }
    >
      <div className="skl-form">
        <TextField
          label="Name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
        />
        <TextField
          label="Description"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
        />
        <TextField
          label="Trigger"
          helper="When an agent should load the skill. Leave empty to use the start of the description."
          value={trigger}
          onChange={(e) => setTrigger(e.target.value)}
        />
        <Select
          label="Category"
          value={category}
          onChange={setPicked}
          options={categories.map((c) => ({ value: c.name, label: c.name }))}
        />
        <TextArea
          label="SKILL.md"
          helper="Optional. The text of the skill; add cards later."
          value={markdown}
          onChange={(e) => setMarkdown(e.target.value)}
        />
      </div>
    </Dialog>
  );
}
