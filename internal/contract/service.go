package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// System serves the overview operations.
type System interface {
	SystemGet(ctx context.Context, in None) (SystemInfo, error)
	MeGet(ctx context.Context, in None) (Me, error)
	VisitMark(ctx context.Context, in VisitMarkIn) (Visit, error)
	AttentionList(ctx context.Context, in AttentionListIn) (ops.List[Attention], error)
	DashboardGet(ctx context.Context, in DashboardGetIn) (Dashboard, error)
	UsageGet(ctx context.Context, in UsageGetIn) (Usage, error)
	AuditList(ctx context.Context, in AuditListIn) (ops.List[AuditRecord], error)
	EventList(ctx context.Context, in EventListIn) (ops.List[Event], error)
}

// Runs serves the runs.
type Runs interface {
	RunList(ctx context.Context, in RunListIn) (ops.List[Run], error)
	RunGet(ctx context.Context, in RunIDIn) (RunDetail, error)
	RunCreate(ctx context.Context, in RunCreateIn) (Run, error)
	RunFanout(ctx context.Context, in RunFanoutIn) (Run, error)
	RunCancel(ctx context.Context, in RunCancelIn) (Run, error)
	RunRetry(ctx context.Context, in RunCancelIn) (Run, error)
	RunRelease(ctx context.Context, in RunCancelIn) (Run, error)
	RunMove(ctx context.Context, in RunMoveIn) (Run, error)
}

// Queue serves the queue and its quotas.
type Queue interface {
	QueueGet(ctx context.Context, in QueueGetIn) (QueueState, error)
	QueuePause(ctx context.Context, in QueuePauseIn) (QueueState, error)
	QueueResume(ctx context.Context, in QueueResumeIn) (QueueState, error)
	QueueClear(ctx context.Context, in QueueClearIn) (QueueClearOut, error)
	QuotaList(ctx context.Context, in QuotaListIn) (ops.List[Quota], error)
	QuotaReset(ctx context.Context, in QuotaResetIn) (Quota, error)
}

// Agents serves the kagent Agents.
type Agents interface {
	AgentList(ctx context.Context, in AgentListIn) (ops.List[Agent], error)
}

// Sessions serves the sessions.
type Sessions interface {
	SessionList(ctx context.Context, in SessionListIn) (ops.List[Session], error)
	SessionSearch(ctx context.Context, in SessionSearchIn) (ops.List[SessionHit], error)
	SessionToolStats(ctx context.Context, in SessionToolStatsIn) (SessionToolStats, error)
	SessionTree(ctx context.Context, in SessionTreeIn) (SessionTree, error)
	SessionGet(ctx context.Context, in SessionIDIn) (Session, error)
	SessionItems(ctx context.Context, in SessionItemsIn) (ops.List[Item], error)
	SessionSend(ctx context.Context, in SessionSendIn) (SessionSendOut, error)
	SessionInboxPoll(ctx context.Context, in SessionInboxPollIn) (SessionInboxPollOut, error)
	SessionInboxAck(ctx context.Context, in SessionInboxAckIn) (SessionInboxAckOut, error)
	SessionInterrupt(ctx context.Context, in SessionInterruptIn) (SessionInterruptOut, error)
	SessionArchive(ctx context.Context, in SessionArchiveIn) (Session, error)
	SessionRecover(ctx context.Context, in SessionIDIn) (Session, error)
	SessionRename(ctx context.Context, in SessionRenameIn) (Session, error)
	SessionDelete(ctx context.Context, in SessionDeleteIn) (Ack, error)
}

// Approvals serves the approvals.
type Approvals interface {
	ApprovalList(ctx context.Context, in ApprovalListIn) (ops.List[Approval], error)
	ApprovalGet(ctx context.Context, in ApprovalIDIn) (Approval, error)
	ApprovalDecide(ctx context.Context, in ApprovalDecideIn) (Approval, error)
}

// Changes serves the changes and their review.
type Changes interface {
	ChangeList(ctx context.Context, in ChangeListIn) (ops.List[Change], error)
	ChangeGet(ctx context.Context, in ChangeIDIn) (Change, error)
	ChangeFileGet(ctx context.Context, in ChangeFileIn) (FileDiff, error)
	ChangeBlobGet(ctx context.Context, in ChangeBlobIn) (Blob, error)
	ChangeCommentAdd(ctx context.Context, in ChangeCommentAddIn) (ReviewComment, error)
	ChangeCommentList(ctx context.Context, in ChangeCommentListIn) (ops.List[ReviewComment], error)
	ChangeCommentDelete(ctx context.Context, in ChangeCommentDeleteIn) (Ack, error)
	ChangeViewedSet(ctx context.Context, in ChangeViewedSetIn) (Viewed, error)
	ChangePatchGet(ctx context.Context, in ChangePatchIn) (Patch, error)
}

// Webhooks serves the webhooks and their deliveries.
type Webhooks interface {
	WebhookList(ctx context.Context, in WebhookListIn) (ops.List[Webhook], error)
	WebhookGet(ctx context.Context, in WebhookNameIn) (Webhook, error)
	WebhookPut(ctx context.Context, in WebhookPutIn) (Webhook, error)
	WebhookDelete(ctx context.Context, in WebhookDeleteIn) (Ack, error)
	WebhookTest(ctx context.Context, in WebhookTestIn) (WebhookTestOut, error)
	DeliveryList(ctx context.Context, in DeliveryListIn) (ops.List[Delivery], error)
	DeliveryGet(ctx context.Context, in DeliveryIDIn) (Delivery, error)
	DeliveryReplay(ctx context.Context, in DeliveryIDIn) (Delivery, error)
}

// Schedules serves the schedules.
type Schedules interface {
	ScheduleList(ctx context.Context, in ScheduleListIn) (ops.List[Schedule], error)
	ScheduleGet(ctx context.Context, in ScheduleNameIn) (Schedule, error)
	SchedulePut(ctx context.Context, in SchedulePutIn) (Schedule, error)
	ScheduleDelete(ctx context.Context, in ScheduleDeleteIn) (Ack, error)
	ScheduleRun(ctx context.Context, in ScheduleRunIn) (Run, error)
	ScheduleSetPaused(ctx context.Context, in ScheduleSetPausedIn) (Schedule, error)
	SchedulePreview(ctx context.Context, in SchedulePreviewIn) (SchedulePreview, error)
}

// Resources serves the settings: any supported Kubernetes kind.
type Resources interface {
	ResourceKindList(ctx context.Context, in ResourceKindListIn) (ops.List[ResourceKind], error)
	ResourceSchemaGet(ctx context.Context, in ResourceKindIn) (ResourceSchema, error)
	ResourceList(ctx context.Context, in ResourceListIn) (ops.List[Resource], error)
	ResourceGet(ctx context.Context, in ResourceIn) (Resource, error)
	ResourceApply(ctx context.Context, in ResourceApplyIn) (Resource, error)
	ResourceDelete(ctx context.Context, in ResourceDeleteIn) (Ack, error)
	ExposedSecretList(ctx context.Context, in ExposedSecretListIn) (ops.List[ExposedSecret], error)
}

// Service is everything the API needs, one small interface per area.
type Service interface {
	System
	Runs
	Queue
	Agents
	Sessions
	Approvals
	Changes
	Webhooks
	Schedules
	Resources
	Matrix
	Alerts
	AgentToolSettings
	Plugins
	Projects
	TemplateSkillsOps
	ToolCatalogueOps
}
