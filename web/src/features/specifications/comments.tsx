import { useState } from "react";
import { useAddSpecComment, useSpecComments } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { Button, Isolate, TextArea, useSnackbar } from "@/ui";
import "./specifications.css";

export function Comments({ target }: { target: string }) {
  const snackbar = useSnackbar();
  const list = useSpecComments(target);
  const add = useAddSpecComment(target);
  const [body, setBody] = useState("");
  return (
    <section aria-label="Comments section" className="spc-form">
      <QueryGate query={list} what="The comments did not load">
        {(comments) =>
          comments.length === 0 ? (
            <p className="type-body-medium spc-muted">No comments yet.</p>
          ) : (
            <ul className="spc-rows type-body-medium" aria-label="Comments">
              {comments.map((c) => (
                <li key={c.id}>
                  <Isolate>{c.body}</Isolate>
                  <span className="spc-muted">{`, ${c.by} on ${c.at}`}</span>
                </li>
              ))}
            </ul>
          )
        }
      </QueryGate>
      <TextArea label="Comment" value={body} onChange={(e) => setBody(e.target.value)} />
      <div className="spc-actions">
        <Button
          disabled={add.isPending || body.trim() === ""}
          onClick={() => add.mutate(body.trim(), { onSuccess: () => setBody(""), onError: (e) => snackbar.show({ message: e.message }) })}
        >
          Post comment
        </Button>
      </div>
    </section>
  );
}
