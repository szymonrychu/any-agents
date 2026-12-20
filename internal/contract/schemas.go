package contract

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// registerEnums declares every string enum open: its schema is a string with
// x-extensible-enum, so a client that meets a new value treats it as unknown.
func registerEnums(r *ops.Registry) {
	ops.EnumOf(r, ops.RoleViewer, ops.RoleOperator, ops.RoleAdmin)
	ops.EnumOf(r, ops.KindRead, ops.KindWrite, ops.KindDestructive)
	ops.EnumOf(r, ops.ActorPerson, ops.ActorHelper, ops.ActorAgent, ops.ActorSystem)
	ops.EnumOf(r, ops.ViaWeb, ops.ViaMCP, ops.ViaAPI, ops.ViaWebhook, ops.ViaSchedule)
	ops.EnumOf(r, ops.OutcomeOK, ops.OutcomeError, ops.OutcomeRefused)
	ops.EnumOf(r, ops.CodeInvalid, ops.CodeUnauthenticated, ops.CodeForbidden, ops.CodeNotFound, ops.CodeConflict,
		ops.CodeManagedByCode, ops.CodePreconditionFailed, ops.CodeLimitReached, ops.CodeUnavailable, ops.CodeInternal)
	ops.EnumOf(r, WaitHeldGrouping, WaitNotBefore, WaitPaused, WaitAgentNotReady, WaitNoSlot, WaitSessionTooLarge,
		WaitAgentLimit, WaitQuota, WaitGroupBusy, WaitKagentUnavailable, WaitRetryBackoff, WaitStopNotConfirmed)
	ops.EnumOf(r, CauseMemoryLimit, CauseCrashed, CauseSilent, CauseWorkerLost, CauseTimeout, CauseUnknown, CauseStopped)
	ops.EnumOf(r, ManagedGit, ManagedHelm, ManagedConsole, ManagedUnknown)
	ops.EnumOf(r, SourceManual, SourceWebhook, SourceSchedule, SourceSession, SourceMatrix)
	ops.EnumOf(r, RunHeld, RunQueued, RunStarting, RunRunning, RunWaitingApproval, RunWaitingInput, RunRecovering,
		RunSucceeded, RunFailed, RunCancelled)
	ops.EnumOf(r, AttemptStart, AttemptContinue, AttemptRecover)
	ops.EnumOf(r, SessionIdle, SessionWorking, SessionWaitingInput, SessionWaitingApproval, SessionStalled,
		SessionCrashed, SessionFailed, SessionDeleted)
	ops.EnumOf(r, ItemFromUser, ItemFromAgent, ItemFromSystem)
	ops.EnumOf(r, ItemText, ItemThought, ItemToolCall, ItemToolResult, ItemStatus, ItemError)
	ops.EnumOf(r, Delivered, AfterTurn, QueuedSend)
	ops.EnumOf(r, ApprovalPush, ApprovalTool, ApprovalQuestion, ApprovalForge)
	ops.EnumOf(r, ApprovalPending, ApprovalApproved, ApprovalRejected, ApprovalExpired, ApprovalSuperseded)
	ops.EnumOf(r, DecisionApprove, DecisionReject)
	ops.EnumOf(r, ChangeKindPush, ChangeKindForge)
	ops.EnumOf(r, ChangePending, ChangeApproved, ChangePushing, ChangePushed, ChangeRejected, ChangeSuperseded,
		ChangeStale, ChangeFailed)
	ops.EnumOf(r, FileAdded, FileModified, FileDeleted, FileRenamed)
	ops.EnumOf(r, WarnForcePush, WarnCI, WarnBidi, WarnInvisible, WarnSecret, WarnOnlyInCommit, WarnSubmodule, WarnSymlink,
		WarnExecutable, WarnTooLarge, WarnNotScanned)
	ops.EnumOf(r, SideOld, SideNew)
	ops.EnumOf(r, LineContext, LineAdd, LineDel)
	ops.EnumOf(r, DeliveryAccepted, DeliveryIgnored, DeliveryRejected, DeliveryFailed)
	ops.EnumOf(r, Usage24h, Usage7d, Usage30d)
	ops.EnumOf(r, ModuleRAG, ModuleSkills, ModulePlugins, ModuleSpecs, ModuleMessages)
	ops.EnumOf(r, ModulePlaceholder, ModuleExternal, ModuleNative)
	ops.EnumOf(r, AttentionApprovePush, AttentionApproveTool, AttentionAnswerQuestion, AttentionApproveForge, AttentionFailedRun,
		AttentionFailedTrigger, AttentionConnectorLogin, AttentionStopNotConfirmed, AttentionKagentUnavailable, AttentionAlertsBlocked)
	ops.EnumOf(r, MatrixChatsNeedYou, MatrixChatsInvited, MatrixChatsAll)
	ops.EnumOf(r, MatrixTriggerAll, MatrixTriggerMention)
	ops.EnumOf(r, MatrixRequestsWaiting, MatrixRequestsRunning, MatrixRequestsFinished, MatrixRequestsAll)
	ops.EnumOf(r, MatrixOpen, MatrixInvite, MatrixAccept)
	ops.EnumOf(r, MatrixPendingConfirmation, MatrixCandidates, MatrixResolving, MatrixConfirmed, MatrixCreating,
		MatrixWorking, MatrixDone, MatrixFailed, MatrixRejected)
	ops.EnumOf(r, MatrixAllowed, MatrixAllowedAccepting, MatrixAllowedAgentNotReady, MatrixStillBlocked, MatrixBlocked,
		MatrixApproved, MatrixRejectedResult)
	ops.EnumOf(r, ClosePaused, CloseEnded, CloseForbidden)
	ops.EnumOf(r, HealthOK, HealthDegraded, HealthDown, HealthUnknown)
}

// registerComponents names the types that outputs share, so the generated
// document defines Run once and every operation refers to it.
func registerComponents(r *ops.Registry) {
	ops.Components(r,
		reflect.TypeFor[AgentRef](), reflect.TypeFor[ObjectRef](), reflect.TypeFor[SecretRef](), reflect.TypeFor[Subject](),
		reflect.TypeFor[Actor](), reflect.TypeFor[WaitReason](), reflect.TypeFor[ManagedBy](), reflect.TypeFor[Condition](),
		reflect.TypeFor[Outcome](), reflect.TypeFor[Run](), reflect.TypeFor[Attempt](), reflect.TypeFor[Quota](),
		reflect.TypeFor[QueueItem](), reflect.TypeFor[PoolSlots](), reflect.TypeFor[QueueState](),
		reflect.TypeFor[Activity](), reflect.TypeFor[Session](), reflect.TypeFor[Subagent](), reflect.TypeFor[Agent](),
		reflect.TypeFor[ToolCall](), reflect.TypeFor[Item](), reflect.TypeFor[SessionHit](),
		reflect.TypeFor[ToolRequest](), reflect.TypeFor[Question](), reflect.TypeFor[Approval](),
		reflect.TypeFor[Commit](), reflect.TypeFor[LostCommit](), reflect.TypeFor[ChangeLost](), reflect.TypeFor[ChangeFile](), reflect.TypeFor[ChangeLFS](), reflect.TypeFor[Check](), reflect.TypeFor[ReviewComment](),
		reflect.TypeFor[Change](), reflect.TypeFor[HunkLine](), reflect.TypeFor[Hunk](),
		reflect.TypeFor[SignatureView](), reflect.TypeFor[Variable](), reflect.TypeFor[DeliveryRef](), reflect.TypeFor[Webhook](),
		reflect.TypeFor[Delivery](), reflect.TypeFor[ScheduleRun](), reflect.TypeFor[Schedule](),
		reflect.TypeFor[ResourceKind](), reflect.TypeFor[Resource](),
		reflect.TypeFor[Module](), reflect.TypeFor[Attention](), reflect.TypeFor[Health](), reflect.TypeFor[PoolUse](),
		reflect.TypeFor[AuditRecord](), reflect.TypeFor[Event](),
		reflect.TypeFor[MatrixAccess](), reflect.TypeFor[MatrixWaiting](), reflect.TypeFor[MatrixChat](),
		reflect.TypeFor[MatrixCandidate](), reflect.TypeFor[MatrixRequest](),
	)
}

// registerRecursive defines SessionNode, which the schema generator cannot
// derive: a Session plus children (itself) and subagents.
func registerRecursive(r *ops.Registry) error {
	node, err := ops.SchemaOf[Session](r)
	if err != nil {
		return err
	}
	sub, err := ops.SchemaOf[[]Subagent](r)
	if err != nil {
		return err
	}
	node.Properties["children"] = &jsonschema.Schema{
		Type: "array", Description: "the sessions it started",
		Items: &jsonschema.Schema{Ref: "#/$defs/SessionNode"},
	}
	sub.Description = "its subagents"
	node.Properties["subagents"] = sub
	node.Required = append(node.Required, "subagents")
	node.PropertyOrder = append(node.PropertyOrder, "children", "subagents")
	ops.Define(r, "SessionNode", node)
	ops.Override[SessionNode](r, &jsonschema.Schema{Ref: "#/$defs/SessionNode"})
	return nil
}
