package gitgate_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/store"
)

func TestForgeChange_ShowsAPullRequestLikeAPushAndIsNeverPushed(t *testing.T) {
	e := newEnv(t, nil)
	e.upstream.commit("one", map[string]string{"a.txt": "a\n"})
	head := e.upstream.commit("two", map[string]string{"b.txt": "b\n", "a.txt": "a2\n"})
	e.upstream.ok("push", "-q", "origin", "HEAD:refs/pull/7/head")
	e.upstream.ok("reset", "-q", "--hard", "HEAD~2")
	e.upstream.ok("push", "-q", "origin", "HEAD:refs/heads/main")

	var ap contract.Approval
	err := store.InTx(t.Context(), e.pool, func(tx pgx.Tx) (err error) {
		ap, err = approval.Create(t.Context(), tx, e.clock, store.System, approval.Request{Kind: contract.ApprovalForge, Title: "Merge",
			Forge: &contract.ForgeCall{Action: "merge", Repository: app, Number: "7"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.gate.ForgeChange(t.Context(), gitgate.ForgeChangeIn{Agent: "agents/dev", Provider: "github", Repository: app, ApprovalID: ap.ID, HeadSHA: head, Base: "main", Title: "Fix"})
	if err != nil || out.ChangeID == "" || out.Reason != "" {
		t.Fatalf("out = %+v, %v", out, err)
	}
	c, err := e.gate.ChangeGet(t.Context(), contract.ChangeIDIn{ID: out.ChangeID})
	if err != nil || c.HeadSHA != head || len(c.Commits) != 2 || len(c.Files) != 2 || c.State != contract.ChangePending || c.ApprovalID != ap.ID || c.Kind != contract.ChangeKindForge {
		t.Fatalf("change = %+v, %v", c, err)
	}
	if d, err := e.gate.ChangeFileGet(t.Context(), contract.ChangeFileIn{ID: out.ChangeID, Path: "a.txt"}); err != nil || len(d.Hunks) == 0 {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	missing, err := e.gate.ForgeChange(t.Context(), gitgate.ForgeChangeIn{Agent: "agents/dev", Provider: "github", Repository: app, ApprovalID: ap.ID, HeadSHA: "0123456789012345678901234567890123456789", Base: "main"})
	if err != nil || missing.ChangeID != "" || missing.Reason == "" {
		t.Fatalf("a head that is gone = %+v, %v", missing, err)
	}
}

func TestForgeChange_AnLFSPointerIsNotScannedAndNotRefused(t *testing.T) {
	e := newEnv(t, nil)
	e.upstream.commit("one", map[string]string{"a.txt": "a\n"})
	head := e.upstream.commit("two", map[string]string{"model.bin": pointerOf([]byte("at the forge"))})
	e.upstream.ok("push", "-q", "origin", "HEAD:refs/pull/8/head")
	e.upstream.ok("reset", "-q", "--hard", "HEAD~1")
	e.upstream.ok("push", "-q", "origin", "HEAD:refs/heads/main")

	var ap contract.Approval
	err := store.InTx(t.Context(), e.pool, func(tx pgx.Tx) (err error) {
		ap, err = approval.Create(t.Context(), tx, e.clock, store.System, approval.Request{Kind: contract.ApprovalForge, Title: "Merge",
			Forge: &contract.ForgeCall{Action: "merge", Repository: app, Number: "8"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.gate.ForgeChange(t.Context(), gitgate.ForgeChangeIn{Agent: "agents/dev", Provider: "github", Repository: app, ApprovalID: ap.ID, HeadSHA: head, Base: "main"})
	if err != nil || out.ChangeID == "" || out.Reason != "" {
		t.Fatalf("out = %+v, %v", out, err)
	}
	c, err := e.gate.ChangeGet(t.Context(), contract.ChangeIDIn{ID: out.ChangeID})
	if err != nil || warned(c, contract.WarnNotScanned, "model.bin") == nil {
		t.Fatalf("warnings = %+v, %v", c.Warnings, err)
	}
}
