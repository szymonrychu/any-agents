package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

// Unimplemented implements every operation of the Service by answering
// unavailable with "not built yet". Embed it in a Service that builds some of
// the areas, so the others keep answering instead of failing to compile.
type Unimplemented struct{}

var _ Service = Unimplemented{}

func notBuilt[T any]() (T, error) {
	var zero T
	return zero, ops.Unavailable("not built yet")
}

func (Unimplemented) SystemGet(context.Context, None) (SystemInfo, error) {
	return notBuilt[SystemInfo]()
}

func (Unimplemented) MeGet(context.Context, None) (Me, error) { return notBuilt[Me]() }

func (Unimplemented) VisitMark(context.Context, VisitMarkIn) (Visit, error) { return notBuilt[Visit]() }

func (Unimplemented) AttentionList(context.Context, AttentionListIn) (ops.List[Attention], error) {
	return notBuilt[ops.List[Attention]]()
}

func (Unimplemented) DashboardGet(context.Context, DashboardGetIn) (Dashboard, error) {
	return notBuilt[Dashboard]()
}

func (Unimplemented) UsageGet(context.Context, UsageGetIn) (Usage, error) { return notBuilt[Usage]() }

func (Unimplemented) AuditList(context.Context, AuditListIn) (ops.List[AuditRecord], error) {
	return notBuilt[ops.List[AuditRecord]]()
}

func (Unimplemented) EventList(context.Context, EventListIn) (ops.List[Event], error) {
	return notBuilt[ops.List[Event]]()
}

func (Unimplemented) RunList(context.Context, RunListIn) (ops.List[Run], error) {
	return notBuilt[ops.List[Run]]()
}

func (Unimplemented) RunGet(context.Context, RunIDIn) (RunDetail, error) {
	return notBuilt[RunDetail]()
}

func (Unimplemented) RunCreate(context.Context, RunCreateIn) (Run, error) { return notBuilt[Run]() }
func (Unimplemented) RunFanout(context.Context, RunFanoutIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) RunCancel(context.Context, RunCancelIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) RunRetry(context.Context, RunCancelIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) RunRelease(context.Context, RunCancelIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) RunMove(context.Context, RunMoveIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) QueueGet(context.Context, QueueGetIn) (QueueState, error) {
	return notBuilt[QueueState]()
}

func (Unimplemented) QueuePause(context.Context, QueuePauseIn) (QueueState, error) {
	return notBuilt[QueueState]()
}

func (Unimplemented) QueueResume(context.Context, QueueResumeIn) (QueueState, error) {
	return notBuilt[QueueState]()
}

func (Unimplemented) QueueClear(context.Context, QueueClearIn) (QueueClearOut, error) {
	return notBuilt[QueueClearOut]()
}

func (Unimplemented) QuotaList(context.Context, QuotaListIn) (ops.List[Quota], error) {
	return notBuilt[ops.List[Quota]]()
}

func (Unimplemented) QuotaReset(context.Context, QuotaResetIn) (Quota, error) {
	return notBuilt[Quota]()
}

func (Unimplemented) AgentList(context.Context, AgentListIn) (ops.List[Agent], error) {
	return notBuilt[ops.List[Agent]]()
}

func (Unimplemented) SessionList(context.Context, SessionListIn) (ops.List[Session], error) {
	return notBuilt[ops.List[Session]]()
}

func (Unimplemented) SessionToolStats(context.Context, SessionToolStatsIn) (SessionToolStats, error) {
	return notBuilt[SessionToolStats]()
}

func (Unimplemented) SessionSearch(context.Context, SessionSearchIn) (ops.List[SessionHit], error) {
	return notBuilt[ops.List[SessionHit]]()
}

func (Unimplemented) SessionTree(context.Context, SessionTreeIn) (SessionTree, error) {
	return notBuilt[SessionTree]()
}

func (Unimplemented) SessionGet(context.Context, SessionIDIn) (Session, error) {
	return notBuilt[Session]()
}

func (Unimplemented) SessionItems(context.Context, SessionItemsIn) (ops.List[Item], error) {
	return notBuilt[ops.List[Item]]()
}

func (Unimplemented) SessionSend(context.Context, SessionSendIn) (SessionSendOut, error) {
	return notBuilt[SessionSendOut]()
}

func (Unimplemented) SessionInterrupt(context.Context, SessionInterruptIn) (SessionInterruptOut, error) {
	return notBuilt[SessionInterruptOut]()
}

func (Unimplemented) SessionArchive(context.Context, SessionArchiveIn) (Session, error) {
	return notBuilt[Session]()
}

func (Unimplemented) SessionRecover(context.Context, SessionIDIn) (Session, error) {
	return notBuilt[Session]()
}

func (Unimplemented) SessionRename(context.Context, SessionRenameIn) (Session, error) {
	return notBuilt[Session]()
}

func (Unimplemented) SessionDelete(context.Context, SessionDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) ApprovalList(context.Context, ApprovalListIn) (ops.List[Approval], error) {
	return notBuilt[ops.List[Approval]]()
}

func (Unimplemented) ApprovalGet(context.Context, ApprovalIDIn) (Approval, error) {
	return notBuilt[Approval]()
}

func (Unimplemented) ApprovalDecide(context.Context, ApprovalDecideIn) (Approval, error) {
	return notBuilt[Approval]()
}

func (Unimplemented) ChangeList(context.Context, ChangeListIn) (ops.List[Change], error) {
	return notBuilt[ops.List[Change]]()
}

func (Unimplemented) ChangeGet(context.Context, ChangeIDIn) (Change, error) {
	return notBuilt[Change]()
}

func (Unimplemented) ChangeFileGet(context.Context, ChangeFileIn) (FileDiff, error) {
	return notBuilt[FileDiff]()
}

func (Unimplemented) ChangeBlobGet(context.Context, ChangeBlobIn) (Blob, error) {
	return notBuilt[Blob]()
}

func (Unimplemented) ChangeCommentAdd(context.Context, ChangeCommentAddIn) (ReviewComment, error) {
	return notBuilt[ReviewComment]()
}

func (Unimplemented) ChangeCommentList(context.Context, ChangeCommentListIn) (ops.List[ReviewComment], error) {
	return notBuilt[ops.List[ReviewComment]]()
}

func (Unimplemented) ChangeCommentDelete(context.Context, ChangeCommentDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) ChangeViewedSet(context.Context, ChangeViewedSetIn) (Viewed, error) {
	return notBuilt[Viewed]()
}

func (Unimplemented) ChangePatchGet(context.Context, ChangePatchIn) (Patch, error) {
	return notBuilt[Patch]()
}

func (Unimplemented) WebhookList(context.Context, WebhookListIn) (ops.List[Webhook], error) {
	return notBuilt[ops.List[Webhook]]()
}

func (Unimplemented) WebhookGet(context.Context, WebhookNameIn) (Webhook, error) {
	return notBuilt[Webhook]()
}

func (Unimplemented) WebhookPut(context.Context, WebhookPutIn) (Webhook, error) {
	return notBuilt[Webhook]()
}

func (Unimplemented) WebhookDelete(context.Context, WebhookDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) WebhookTest(context.Context, WebhookTestIn) (WebhookTestOut, error) {
	return notBuilt[WebhookTestOut]()
}

func (Unimplemented) DeliveryList(context.Context, DeliveryListIn) (ops.List[Delivery], error) {
	return notBuilt[ops.List[Delivery]]()
}

func (Unimplemented) DeliveryGet(context.Context, DeliveryIDIn) (Delivery, error) {
	return notBuilt[Delivery]()
}

func (Unimplemented) DeliveryReplay(context.Context, DeliveryIDIn) (Delivery, error) {
	return notBuilt[Delivery]()
}

func (Unimplemented) ScheduleList(context.Context, ScheduleListIn) (ops.List[Schedule], error) {
	return notBuilt[ops.List[Schedule]]()
}

func (Unimplemented) ScheduleGet(context.Context, ScheduleNameIn) (Schedule, error) {
	return notBuilt[Schedule]()
}

func (Unimplemented) SchedulePut(context.Context, SchedulePutIn) (Schedule, error) {
	return notBuilt[Schedule]()
}

func (Unimplemented) ScheduleDelete(context.Context, ScheduleDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) ScheduleRun(context.Context, ScheduleRunIn) (Run, error) { return notBuilt[Run]() }

func (Unimplemented) ScheduleSetPaused(context.Context, ScheduleSetPausedIn) (Schedule, error) {
	return notBuilt[Schedule]()
}

func (Unimplemented) SchedulePreview(context.Context, SchedulePreviewIn) (SchedulePreview, error) {
	return notBuilt[SchedulePreview]()
}

func (Unimplemented) ResourceKindList(context.Context, ResourceKindListIn) (ops.List[ResourceKind], error) {
	return notBuilt[ops.List[ResourceKind]]()
}

func (Unimplemented) ResourceSchemaGet(context.Context, ResourceKindIn) (ResourceSchema, error) {
	return notBuilt[ResourceSchema]()
}

func (Unimplemented) ResourceList(context.Context, ResourceListIn) (ops.List[Resource], error) {
	return notBuilt[ops.List[Resource]]()
}

func (Unimplemented) ResourceGet(context.Context, ResourceIn) (Resource, error) {
	return notBuilt[Resource]()
}

func (Unimplemented) ResourceApply(context.Context, ResourceApplyIn) (Resource, error) {
	return notBuilt[Resource]()
}

func (Unimplemented) ExposedSecretList(context.Context, ExposedSecretListIn) (ops.List[ExposedSecret], error) {
	return notBuilt[ops.List[ExposedSecret]]()
}

func (Unimplemented) ResourceDelete(context.Context, ResourceDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) MatrixChatList(context.Context, MatrixChatListIn) (ops.List[MatrixChat], error) {
	return notBuilt[ops.List[MatrixChat]]()
}

func (Unimplemented) MatrixChatGet(context.Context, MatrixChatIn) (MatrixChat, error) {
	return notBuilt[MatrixChat]()
}

func (Unimplemented) MatrixChatAllow(context.Context, MatrixChatAllowIn) (MatrixChatResult, error) {
	return notBuilt[MatrixChatResult]()
}

func (Unimplemented) MatrixChatBlock(context.Context, MatrixChatBlockIn) (MatrixChatResult, error) {
	return notBuilt[MatrixChatResult]()
}

func (Unimplemented) MatrixRequestList(context.Context, MatrixRequestListIn) (ops.List[MatrixRequest], error) {
	return notBuilt[ops.List[MatrixRequest]]()
}

func (Unimplemented) MatrixRequestGet(context.Context, MatrixRequestIn) (MatrixRequest, error) {
	return notBuilt[MatrixRequest]()
}

func (Unimplemented) MatrixRequestApprove(context.Context, MatrixRequestApproveIn) (MatrixRequestResult, error) {
	return notBuilt[MatrixRequestResult]()
}

func (Unimplemented) MatrixRequestReject(context.Context, MatrixRequestRejectIn) (MatrixRequestResult, error) {
	return notBuilt[MatrixRequestResult]()
}

func (Unimplemented) AlertSettingsGet(context.Context, None) (AlertSettings, error) {
	return notBuilt[AlertSettings]()
}

func (Unimplemented) AlertSettingsPut(context.Context, AlertSettingsPutIn) (AlertSettings, error) {
	return notBuilt[AlertSettings]()
}

func (Unimplemented) AgentToolsGet(context.Context, None) (AgentToolList, error) {
	return notBuilt[AgentToolList]()
}

func (Unimplemented) AgentToolsPut(context.Context, AgentToolsPutIn) (AgentToolList, error) {
	return notBuilt[AgentToolList]()
}

// MatrixOff answers the Matrix and alert operations when no Matrix address is set.
type MatrixOff struct{}

var (
	_ Matrix = MatrixOff{}
	_ Alerts = MatrixOff{}
)

func notConnected[T any]() (T, error) {
	var zero T
	return zero, ops.Unavailable("Matrix is not connected")
}

func (MatrixOff) MatrixChatList(context.Context, MatrixChatListIn) (ops.List[MatrixChat], error) {
	return notConnected[ops.List[MatrixChat]]()
}

func (MatrixOff) MatrixChatGet(context.Context, MatrixChatIn) (MatrixChat, error) {
	return notConnected[MatrixChat]()
}

func (MatrixOff) MatrixChatAllow(context.Context, MatrixChatAllowIn) (MatrixChatResult, error) {
	return notConnected[MatrixChatResult]()
}

func (MatrixOff) MatrixChatBlock(context.Context, MatrixChatBlockIn) (MatrixChatResult, error) {
	return notConnected[MatrixChatResult]()
}

func (MatrixOff) MatrixRequestList(context.Context, MatrixRequestListIn) (ops.List[MatrixRequest], error) {
	return notConnected[ops.List[MatrixRequest]]()
}

func (MatrixOff) MatrixRequestGet(context.Context, MatrixRequestIn) (MatrixRequest, error) {
	return notConnected[MatrixRequest]()
}

func (MatrixOff) MatrixRequestApprove(context.Context, MatrixRequestApproveIn) (MatrixRequestResult, error) {
	return notConnected[MatrixRequestResult]()
}

func (MatrixOff) MatrixRequestReject(context.Context, MatrixRequestRejectIn) (MatrixRequestResult, error) {
	return notConnected[MatrixRequestResult]()
}

func (MatrixOff) AlertSettingsGet(context.Context, None) (AlertSettings, error) {
	return notConnected[AlertSettings]()
}

func (MatrixOff) AlertSettingsPut(context.Context, AlertSettingsPutIn) (AlertSettings, error) {
	return notConnected[AlertSettings]()
}

func (Unimplemented) PluginScan(context.Context, PluginScanIn) (PluginScanned, error) {
	return notBuilt[PluginScanned]()
}

func (Unimplemented) PluginAdd(context.Context, PluginAddIn) (Plugin, error) {
	return notBuilt[Plugin]()
}

func (Unimplemented) PluginList(context.Context, PluginListIn) (ops.List[Plugin], error) {
	return notBuilt[ops.List[Plugin]]()
}

func (Unimplemented) PluginGet(context.Context, PluginIDIn) (Plugin, error) {
	return notBuilt[Plugin]()
}

func (Unimplemented) PluginDelete(context.Context, PluginDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) PluginUsage(context.Context, PluginIDIn) (PluginUsage, error) {
	return notBuilt[PluginUsage]()
}

func (Unimplemented) ProjectCreate(context.Context, ProjectCreateIn) (ProjectInfo, error) {
	return notBuilt[ProjectInfo]()
}

func (Unimplemented) ProjectUpdate(context.Context, ProjectUpdateIn) (ProjectInfo, error) {
	return notBuilt[ProjectInfo]()
}

func (Unimplemented) ProjectDelete(context.Context, ProjectDeleteIn) (Ack, error) {
	return notBuilt[Ack]()
}

func (Unimplemented) ProjectList(context.Context, ProjectListIn) (ops.List[ProjectInfo], error) {
	return notBuilt[ops.List[ProjectInfo]]()
}

func (Unimplemented) TemplateSkillsAdd(context.Context, TemplateSkillsAddIn) (TemplateSkillsAddOut, error) {
	return notBuilt[TemplateSkillsAddOut]()
}

func (Unimplemented) TemplateSkillsList(context.Context, TemplateSkillsListIn) (ops.List[TemplateSkills], error) {
	return notBuilt[ops.List[TemplateSkills]]()
}

func (Unimplemented) TemplateSkillsRemove(context.Context, TemplateSkillsRemoveIn) (TemplateSkillsRemoveOut, error) {
	return notBuilt[TemplateSkillsRemoveOut]()
}

func (Unimplemented) ToolCatalogueList(context.Context, ToolCatalogueListIn) (ops.List[CatalogueTool], error) {
	return notBuilt[ops.List[CatalogueTool]]()
}

func (Unimplemented) SessionInboxPoll(context.Context, SessionInboxPollIn) (SessionInboxPollOut, error) {
	return notBuilt[SessionInboxPollOut]()
}

func (Unimplemented) SessionInboxAck(context.Context, SessionInboxAckIn) (SessionInboxAckOut, error) {
	return notBuilt[SessionInboxAckOut]()
}
