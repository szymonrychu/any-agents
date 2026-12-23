package contract

import (
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	get    = "GET"
	post   = "POST"
	put    = "PUT"
	patch  = "PATCH"
	del    = "DELETE"
	read   = ops.KindRead
	write  = ops.KindWrite
	destr  = ops.KindDestructive
	viewer = ops.RoleViewer
	oper   = ops.RoleOperator
	admin  = ops.RoleAdmin
)

// Register adds every operation of the API to reg, served by svc. It returns
// the registry's accumulated error: nil when every operation was accepted.
func Register(reg *ops.Registry, svc Service) error {
	registerEnums(reg)
	registerComponents(reg)
	if err := registerRecursive(reg); err != nil {
		return err
	}
	registerSystem(reg, svc)
	registerRuns(reg, svc)
	registerQueue(reg, svc)
	registerAgents(reg, svc)
	registerSessions(reg, svc)
	registerApprovals(reg, svc)
	registerChanges(reg, svc)
	registerWebhooks(reg, svc)
	registerSchedules(reg, svc)
	registerResources(reg, svc)
	registerMatrix(reg, svc)
	registerAlerts(reg, svc)
	registerAgentTools(reg, svc)
	registerPlugins(reg, svc)
	registerProjects(reg, svc)
	registerTemplateSkills(reg, svc)
	registerToolCatalogue(reg, svc)
	return reg.Err()
}

func registerSystem(r *ops.Registry, s System) {
	const tag = "system"
	ops.Add(r, ops.Op{Name: "system_get", Summary: "Describe the service", Description: "Name, version, whether kagent is reachable, feature switches and the modules with where each lives.",
		Method: get, Path: "/system", Kind: read, Role: viewer, Tag: tag}, s.SystemGet)
	ops.Add(r, ops.Op{Name: "me_get", Summary: "Describe the caller", Description: "The actor, its roles, the operations it may call, its login session and its last marked visit.",
		Method: get, Path: "/me", Kind: read, Role: viewer, AllowAgent: true, AgentUngated: true, Tag: tag}, s.MeGet)
	ops.Add(r, ops.Op{Name: "visit_mark", Summary: "Mark a visit", Description: "Keeps the time of the caller's last visit on the server, per person.",
		Method: post, Path: "/me/visit", Kind: write, Role: viewer, Tag: tag}, s.VisitMark)
	ops.Add(r, ops.Op{Name: "attention_list", Summary: "List what waits for a person", Description: "Approvals, questions, failed runs, failed triggers, stops that are not confirmed and an outage of kagent, oldest first.",
		Method: get, Path: "/attention", Kind: read, Role: viewer, Tag: tag}, s.AttentionList)
	ops.Add(r, ops.Op{Name: "dashboard_get", Summary: "Get the dashboard", Description: "Queue, sessions, approvals, worker pools, component health and the last 24 hours.",
		Method: get, Path: "/dashboard", Kind: read, Role: viewer, Tag: tag}, s.DashboardGet)
	ops.Add(r, ops.Op{Name: "usage_get", Summary: "Get usage over time", Description: "Sessions started, runs succeeded and failed and run seconds per bucket of time (hourly for 24h, daily for 7d and 30d), in total and per agent.",
		Method: get, Path: "/usage", Kind: read, Role: viewer, Tag: tag}, s.UsageGet)
	ops.Add(r, ops.Op{Name: "audit_list", Summary: "List the audit trail", Description: "Every write and destructive call, refused ones included, newest first.",
		Method: get, Path: "/audit", Kind: read, Role: oper, Tag: tag}, s.AuditList)
	ops.Add(r, ops.Op{Name: "event_list", Summary: "Read the event log", Description: "The same data as the /events stream, as a page; with wait it long polls up to 30s for news.",
		Method: get, Path: "/event-log", Kind: read, Role: viewer, Tag: tag}, s.EventList)
}

func registerRuns(r *ops.Registry, s Runs) {
	const tag = "runs"
	ops.Add(r, ops.Op{Name: "run_list", Summary: "List runs", Description: "Runs, newest first; filter by state, agent, source, group key, session or source_ref.",
		Method: get, Path: "/runs", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.RunList)
	ops.Add(r, ops.Op{Name: "run_get", Summary: "Get a run", Description: "A run with its attempts, the deliveries joined into it and its quota usage.",
		Method: get, Path: "/runs/{id}", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.RunGet)
	ops.Add(r, ops.Op{Name: "run_create", Summary: "Create a run", Description: "Queues one piece of agent work. The same idempotency_key and input gives the same run for 24 hours.",
		Method: post, Path: "/runs", Kind: write, Role: oper, AllowAgent: true, Tag: tag}, s.RunCreate)
	ops.Add(r, ops.Op{Name: "run_fanout", Summary: "Start the caller's own agent in one project", Description: "For an agent listed in " + brand.EnvPrefix + "AGENT_FANOUT whose session is bound to global: starts the same agent bound to project_id, as a child of the calling session, with a prompt built from project_id and since only. One run per calling session and project.",
		Method: post, Path: "/runs/fanout", Kind: write, Role: oper, AllowAgent: true, Tag: tag}, s.RunFanout)
	ops.Add(r, ops.Op{Name: "run_cancel", Summary: "Cancel a run", Description: "Removes a waiting run from the queue or stops a running one. On a run that is starting or running it answers at once with the run and cancel_requested_at set, while the run settles; it is cancelled when its state says so.",
		Method: post, Path: "/runs/{id}/cancel", Kind: destr, Role: oper, Tag: tag}, s.RunCancel)
	ops.Add(r, ops.Op{Name: "run_retry", Summary: "Retry a run", Description: "Starts a failed or cancelled run again as a new attempt.",
		Method: post, Path: "/runs/{id}/retry", Kind: write, Role: oper, Tag: tag}, s.RunRetry)
	ops.Add(r, ops.Op{Name: "run_release", Summary: "Release a run whose stop is not confirmed", Description: "Ends a cancelled run whose session could not be stopped and frees its slot. The session may still be running in kagent: look there first. Answers conflict when no stop of the run failed.",
		Method: post, Path: "/runs/{id}/release", Kind: destr, Role: admin, Tag: tag}, s.RunRelease)
	ops.Add(r, ops.Op{Name: "run_move", Summary: "Change the priority of a run", Description: "Moves a queued run up or down the queue.",
		Method: post, Path: "/runs/{id}/priority", Kind: write, Role: oper, Tag: tag}, s.RunMove)
}

func registerQueue(r *ops.Registry, s Queue) {
	const tag = "queue"
	ops.Add(r, ops.Op{Name: "queue_get", Summary: "Get the queue", Description: "Whether it is paused, run counts by state, the waiting runs in order with their wait reason, and slots per pool.",
		Method: get, Path: "/queue", Kind: read, Role: viewer, Tag: tag}, s.QueueGet)
	ops.Add(r, ops.Op{Name: "queue_pause", Summary: "Pause the queue", Description: "Holds back new starts, for one agent or for all. Running work continues.",
		Method: post, Path: "/queue/pause", Kind: write, Role: oper, Tag: tag}, s.QueuePause)
	ops.Add(r, ops.Op{Name: "queue_resume", Summary: "Resume the queue", Description: "Lets held runs start again, for one agent or for all.",
		Method: post, Path: "/queue/resume", Kind: write, Role: oper, Tag: tag}, s.QueueResume)
	ops.Add(r, ops.Op{Name: "queue_clear", Summary: "Clear the queue", Description: "Cancels every run that has not finished, or those in the given states, or those of one session, in one call. Held and queued runs are cancelled at once; the others get a cancel request that the dispatcher settles, as run_cancel does.",
		Method: post, Path: "/queue/clear", Kind: destr, Role: oper, Tag: tag}, s.QueueClear)
	ops.Add(r, ops.Op{Name: "quota_list", Summary: "List quotas", Description: "Run quotas with their usage in the current window.",
		Method: get, Path: "/quotas", Kind: read, Role: viewer, Tag: tag}, s.QuotaList)
	ops.Add(r, ops.Op{Name: "quota_reset", Summary: "Reset a quota", Description: "Sets the usage of a quota back to zero.",
		Method: post, Path: "/quotas/{key}/reset", Kind: write, Role: admin, Tag: tag}, s.QuotaReset)
}

func registerAgents(r *ops.Registry, s Agents) {
	ops.Add(r, ops.Op{Name: "agent_list", Summary: "List agents", Description: "kagent Agents with readiness, harness, pool, model, warnings and live counts.",
		Method: get, Path: "/agents", Kind: read, Role: viewer, AllowAgent: true, Tag: "agents"}, s.AgentList)
}

func registerSessions(r *ops.Registry, s Sessions) {
	const tag = "sessions"
	ops.Add(r, ops.Op{Name: "session_list", Summary: "List sessions", Description: "Sessions, most recently active first, or oldest first with oldest; page with next_cursor.",
		Method: get, Path: "/sessions", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.SessionList)
	ops.Add(r, ops.Op{Name: "session_search", Summary: "Search transcripts", Description: "Transcript items whose text contains query, case insensitive, newest first, with a masked snippet around the match; filter by agent, since and tool (a tool call name, exact or a prefix ending with * or _; with tool the query is optional); page with next_cursor.",
		Method: get, Path: "/sessions/search", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.SessionSearch)
	ops.Add(r, ops.Op{Name: "session_tool_stats", Summary: "Count tool calls", Description: "How often each tool was called since a time, and the 20 most frequent runs of 2 to 4 consecutive tool calls with up to 5 example sessions each; filter by agent.",
		Method: get, Path: "/sessions/tool-stats", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.SessionToolStats)
	ops.Add(r, ops.Op{Name: "session_tree", Summary: "Get the session tree", Description: "Sessions nested under the session that started them, in groups by project, else by agent.",
		Method: get, Path: "/session-tree", Kind: read, Role: viewer, Tag: tag}, s.SessionTree)
	ops.Add(r, ops.Op{Name: "session_get", Summary: "Get a session", Method: get, Path: "/sessions/{id}", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.SessionGet)
	ops.Add(r, ops.Op{Name: "session_items", Summary: "Read a transcript", Description: "Items oldest first: after a cursor, before a seq (the newest of those) or the newest page with tail; at most one of the three. next_cursor is always the seq of the last item returned, to continue with after. The turns kagent has of a session this service did not start are stored on the first read; a transcript removed by the retention is not fetched again. With wait it long polls up to 30s. The stream equivalent is /sessions/{id}/stream.",
		Method: get, Path: "/sessions/{id}/items", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.SessionItems)
	ops.Add(r, ops.Op{Name: "session_send", Summary: "Send a message to a session", Description: "A session whose harness reads a live inbox takes the message into its running turn (delivered; a message the harness took but did not ack is answered delivered once the harness polls again, and is queued when its turn ended or the harness went quiet); otherwise, or when the harness does not take it in time, it is queued as a new run (queued). While a tool approval waits for a session whose harness polls the inbox the message is dropped with a conflict error. The lane (regular or interrupt) applies to live delivery only; a queued message ignores it. The answer says which.",
		Method: post, Path: "/sessions/{id}/messages", Kind: write, Role: oper, AllowAgent: true, Tag: tag}, s.SessionSend)
	ops.Add(r, ops.Op{Name: "session_inbox_poll", Summary: "Poll the inbox of the own session", Description: "For the harness of a session: takes the messages sent to the running turn, oldest first, and marks them claimed, so a message is handed out once; with wait it long polls up to 30s. Only the session itself may call it. It writes (claims, poller heartbeat), so it is a POST.",
		Method: post, Path: "/sessions/{id}/inbox/poll", Kind: write, Role: oper, AllowAgent: true, AgentUngated: true, Tag: tag}, s.SessionInboxPoll)
	ops.Add(r, ops.Op{Name: "session_inbox_ack", Summary: "Answer an inbox message", Description: "For the harness of a session: delivered when the message went into the turn, refused (reason approval_pending while a tool approval waits) when it did not. Idempotent: a message that ended already answers its state.",
		Method: post, Path: "/sessions/{id}/inbox/{msg}/ack", Kind: write, Role: oper, AllowAgent: true, AgentUngated: true, Tag: tag}, s.SessionInboxAck)
	ops.Add(r, ops.Op{Name: "session_interrupt", Summary: "Interrupt a session", Description: "Cancels the active turn and answers the sessions that were stopped. kagent has no pause: stop plus a new message continues the session.",
		Method: post, Path: "/sessions/{id}/interrupt", Kind: destr, Role: oper, Tag: tag}, s.SessionInterrupt)
	ops.Add(r, ops.Op{Name: "session_archive", Summary: "Archive or restore a session", Description: "Hides it from the default lists; deletes nothing.",
		Method: post, Path: "/sessions/{id}/archive", Kind: write, Role: oper, Tag: tag}, s.SessionArchive)
	ops.Add(r, ops.Op{Name: "session_recover", Summary: "Recover a crashed session", Description: "Reverts a crashed runtime and continues the session.",
		Method: post, Path: "/sessions/{id}/recover", Kind: write, Role: oper, Tag: tag}, s.SessionRecover)
	ops.Add(r, ops.Op{Name: "session_rename", Summary: "Rename a session", Method: patch, Path: "/sessions/{id}", Kind: write, Role: oper, Tag: tag}, s.SessionRename)
	ops.Add(r, ops.Op{Name: "session_delete", Summary: "Delete a session", Description: "Deletes the session and its transcript. A working session or one with children needs force.",
		Method: del, Path: "/sessions/{id}", Kind: destr, Role: oper, Tag: tag}, s.SessionDelete)
}

func registerApprovals(r *ops.Registry, s Approvals) {
	const tag = "approvals"
	ops.Add(r, ops.Op{Name: "approval_list", Summary: "List approvals", Method: get, Path: "/approvals", Kind: read, Role: viewer, Tag: tag}, s.ApprovalList)
	ops.Add(r, ops.Op{Name: "approval_get", Summary: "Get an approval", Method: get, Path: "/approvals/{id}", Kind: read, Role: viewer, Tag: tag}, s.ApprovalGet)
	ops.Add(r, ops.Op{Name: "approval_decide", Summary: "Decide an approval", Description: "Approve or reject. A push approval needs expected_head equal to the change's head_sha, else conflict. A reject sends the comment and the open review comments of the change back to the agent.",
		Method: post, Path: "/approvals/{id}/decision", Kind: write, Role: oper, Tag: tag}, s.ApprovalDecide)
}

func registerChanges(r *ops.Registry, s Changes) {
	const tag = "changes"
	ops.Add(r, ops.Op{Name: "change_list", Summary: "List changes", Method: get, Path: "/changes", Kind: read, Role: viewer, Tag: tag}, s.ChangeList)
	ops.Add(r, ops.Op{Name: "change_get", Summary: "Get a change", Description: "Commits, files with stats, warnings and checks.",
		Method: get, Path: "/changes/{id}", Kind: read, Role: viewer, Tag: tag}, s.ChangeGet)
	ops.Add(r, ops.Op{Name: "change_file_get", Summary: "Get the diff of one file", Description: "Structured hunks of one file of the change.",
		Method: get, Path: "/changes/{id}/file", Kind: read, Role: viewer, Tag: tag}, s.ChangeFileGet)
	ops.Add(r, ops.Op{Name: "change_blob_get", Summary: "Get one side of a file", Description: "The full text of the old or new side of a file, to open context around a hunk.",
		Method: get, Path: "/changes/{id}/blob", Kind: read, Role: viewer, Tag: tag}, s.ChangeBlobGet)
	ops.Add(r, ops.Op{Name: "change_comment_add", Summary: "Comment on a line of a change",
		Method: post, Path: "/changes/{id}/comments", Kind: write, Role: oper, Tag: tag}, s.ChangeCommentAdd)
	ops.Add(r, ops.Op{Name: "change_comment_list", Summary: "List the review comments of a change",
		Method: get, Path: "/changes/{id}/comments", Kind: read, Role: viewer, Tag: tag}, s.ChangeCommentList)
	ops.Add(r, ops.Op{Name: "change_comment_delete", Summary: "Delete a review comment",
		Method: del, Path: "/changes/{id}/comments/{comment_id}", Kind: destr, Role: oper, Tag: tag}, s.ChangeCommentDelete)
	ops.Add(r, ops.Op{Name: "change_viewed_set", Summary: "Mark a file viewed", Description: "Per person; a new head of the change resets the marks.",
		Method: put, Path: "/changes/{id}/viewed", Kind: write, Role: viewer, Tag: tag}, s.ChangeViewedSet)
	ops.Add(r, ops.Op{Name: "change_patch_get", Summary: "Get the whole patch", Description: "The unified diff of the change, or of one of its commits, as text, cut at a limit with truncated set.",
		Method: get, Path: "/changes/{id}/patch", Kind: read, Role: viewer, Tag: tag}, s.ChangePatchGet)
}

func registerWebhooks(r *ops.Registry, s Webhooks) {
	const tag = "webhooks"
	ops.Add(r, ops.Op{Name: "webhook_list", Summary: "List webhooks", Method: get, Path: "/webhooks", Kind: read, Role: viewer, Tag: tag}, s.WebhookList)
	ops.Add(r, ops.Op{Name: "webhook_get", Summary: "Get a webhook", Method: get, Path: "/webhooks/{name}", Kind: read, Role: viewer, Tag: tag}, s.WebhookGet)
	ops.Add(r, ops.Op{Name: "webhook_put", Summary: "Create or replace a webhook", Description: "Writes the Webhook object. A webhook names a Secret and key for its signature; secret values are never accepted or returned.",
		Method: put, Path: "/webhooks/{name}", Kind: write, Role: admin, Tag: tag}, s.WebhookPut)
	ops.Add(r, ops.Op{Name: "webhook_delete", Summary: "Delete a webhook", Method: del, Path: "/webhooks/{name}", Kind: destr, Role: admin, Tag: tag}, s.WebhookDelete)
	ops.Add(r, ops.Op{Name: "webhook_test", Summary: "Test a webhook against a sample event", Description: "Renders and shows the rule, group key and prompt. Starts nothing.",
		Method: post, Path: "/webhooks/{name}/test", Kind: read, Role: oper, Tag: tag}, s.WebhookTest)
	ops.Add(r, ops.Op{Name: "delivery_list", Summary: "List deliveries", Method: get, Path: "/deliveries", Kind: read, Role: viewer, Tag: tag}, s.DeliveryList)
	ops.Add(r, ops.Op{Name: "delivery_get", Summary: "Get a delivery", Method: get, Path: "/deliveries/{id}", Kind: read, Role: viewer, Tag: tag}, s.DeliveryGet)
	ops.Add(r, ops.Op{Name: "delivery_replay", Summary: "Replay a delivery", Description: "Runs the delivery through the webhook rules again.",
		Method: post, Path: "/deliveries/{id}/replay", Kind: write, Role: oper, Tag: tag}, s.DeliveryReplay)
}

func registerSchedules(r *ops.Registry, s Schedules) {
	const tag = "schedules"
	ops.Add(r, ops.Op{Name: "schedule_list", Summary: "List schedules", Method: get, Path: "/schedules", Kind: read, Role: viewer, Tag: tag}, s.ScheduleList)
	ops.Add(r, ops.Op{Name: "schedule_get", Summary: "Get a schedule", Method: get, Path: "/schedules/{name}", Kind: read, Role: viewer, Tag: tag}, s.ScheduleGet)
	ops.Add(r, ops.Op{Name: "schedule_put", Summary: "Create or replace a schedule", Method: put, Path: "/schedules/{name}", Kind: write, Role: admin, Tag: tag}, s.SchedulePut)
	ops.Add(r, ops.Op{Name: "schedule_delete", Summary: "Delete a schedule", Method: del, Path: "/schedules/{name}", Kind: destr, Role: admin, Tag: tag}, s.ScheduleDelete)
	ops.Add(r, ops.Op{Name: "schedule_run", Summary: "Run a schedule now", Description: "Starts the run the schedule would start at its next time, now.",
		Method: post, Path: "/schedules/{name}/run", Kind: write, Role: oper, Tag: tag}, s.ScheduleRun)
	ops.Add(r, ops.Op{Name: "schedule_set_paused", Summary: "Pause or resume a schedule", Method: post, Path: "/schedules/{name}/paused", Kind: write, Role: oper, Tag: tag}, s.ScheduleSetPaused)
	ops.Add(r, ops.Op{Name: "schedule_preview", Summary: "Preview a cron", Description: "The next start times of a cron expression in a time zone.",
		Method: post, Path: "/schedule-preview", Kind: read, Role: viewer, Tag: tag}, s.SchedulePreview)
}

func registerResources(r *ops.Registry, s Resources) {
	const tag = "resources"
	ops.Add(r, ops.Op{Name: "resource_kind_list", Summary: "List the supported kinds", Description: "Kubernetes kinds the settings can show: id, group, version, kind, title, section, writable and namespaced.",
		Method: get, Path: "/resource-kinds", Kind: read, Role: viewer, Tag: tag}, s.ResourceKindList)
	ops.Add(r, ops.Op{Name: "resource_schema_get", Summary: "Get the schema of a kind", Description: "The OpenAPI v3 schema of the CRD as the cluster serves it.",
		Method: get, Path: "/resource-kinds/{kind}/schema", Kind: read, Role: viewer, Tag: tag}, s.ResourceSchemaGet)
	ops.Add(r, ops.Op{Name: "resource_list", Summary: "List the objects of a kind", Method: get, Path: "/resources/{kind}", Kind: read, Role: viewer, Tag: tag}, s.ResourceList)
	ops.Add(r, ops.Op{Name: "resource_get", Summary: "Get an object", Description: "The complete object, its YAML, conditions, the objects that use it and where it is managed. Secret values are never returned.",
		Method: get, Path: "/resources/{kind}/{namespace}/{name}", Kind: read, Role: viewer, Tag: tag}, s.ResourceGet)
	ops.Add(r, ops.Op{Name: "resource_apply", Summary: "Create or replace an object", Description: "Takes object or yaml. A stale resource_version is a conflict, an object managed by git or helm is managed_by_code, field errors come back in details.fields.",
		Method: put, Path: "/resources/{kind}/{namespace}/{name}", Kind: write, Role: admin, Tag: tag}, s.ResourceApply)
	ops.Add(r, ops.Op{Name: "resource_delete", Summary: "Delete an object", Method: del, Path: "/resources/{kind}/{namespace}/{name}", Kind: destr, Role: admin, Tag: tag}, s.ResourceDelete)
	ops.Add(r, ops.Op{Name: "exposed_secret_list", Summary: "List the Secrets exposed for discovery", Description: "Secrets labelled any-agents/exposed=true in the namespaces where secret discovery is on: name, namespace and the names of the keys. Secret values are never returned.",
		Method: get, Path: "/exposed-secrets", Kind: read, Role: viewer, Tag: tag}, s.ExposedSecretList)
}

func registerMatrix(r *ops.Registry, s Matrix) {
	const tag = "matrix"
	// Open to agents by the owner's decision 140. Which agents may use them is a setting of the Matrix area, empty by default,
	// and the connector enforces the limits on sessions that serve other chats.
	ops.Add(r, ops.Op{Name: "matrix_chat_list", Summary: "List Matrix chats", Description: "Chats of the Matrix connector, by default the ones that wait for a person. Passed through; names are chosen by strangers and are never stored here.",
		Method: get, Path: "/matrix/chats", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.MatrixChatList)
	ops.Add(r, ops.Op{Name: "matrix_chat_get", Summary: "Get a Matrix chat", Method: get, Path: "/matrix/chats/{room_id}", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.MatrixChatGet)
	ops.Add(r, ops.Op{Name: "matrix_chat_allow", Summary: "Allow a Matrix chat", Description: "Lets the chat talk to agents and accepts its invite or message request. Send the seen value of the chat as it was shown; a changed chat is a conflict.",
		Method: post, Path: "/matrix/chats/{room_id}/allow", Kind: write, Role: admin, AllowAgent: true, Tag: tag}, s.MatrixChatAllow)
	ops.Add(r, ops.Op{Name: "matrix_chat_block", Summary: "Block a Matrix chat", Description: "Adds the deny rule for the chat.",
		Method: post, Path: "/matrix/chats/{room_id}/block", Kind: write, Role: oper, AllowAgent: true, Tag: tag}, s.MatrixChatBlock)
	ops.Add(r, ops.Op{Name: "matrix_request_list", Summary: "List Matrix requests", Description: "Requests of agents to open, invite to or accept chats, by default the ones that wait.",
		Method: get, Path: "/matrix/requests", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.MatrixRequestList)
	ops.Add(r, ops.Op{Name: "matrix_request_get", Summary: "Get a Matrix request", Method: get, Path: "/matrix/requests/{id}", Kind: read, Role: viewer, AllowAgent: true, Tag: tag}, s.MatrixRequestGet)
	ops.Add(r, ops.Op{Name: "matrix_request_approve", Summary: "Approve a Matrix request", Description: "Lets the connector carry the request out in the background. In state Candidates send the pick of the chosen candidate.",
		Method: post, Path: "/matrix/requests/{id}/approve", Kind: write, Role: admin, AllowAgent: true, Tag: tag}, s.MatrixRequestApprove)
	ops.Add(r, ops.Op{Name: "matrix_request_reject", Summary: "Reject a Matrix request", Method: post, Path: "/matrix/requests/{id}/reject", Kind: write, Role: oper, AllowAgent: true, Tag: tag}, s.MatrixRequestReject)
}

func registerAgentTools(r *ops.Registry, s AgentToolSettings) {
	const tag = "agent-tools"
	ops.Add(r, ops.Op{Name: "agent_tools_get", Summary: "Get the operations agents may call", Description: "Every operation that kagent agents can call at all, with its kind and whether the settings allow it now.",
		Method: get, Path: "/agent-tools", Kind: read, Role: viewer, Tag: tag}, s.AgentToolsGet)
	ops.Add(r, ops.Op{Name: "agent_tools_put", Summary: "Change the operations agents may call", Description: "Replaces the set of operations that kagent agents may call. Only operations that agents can call at all are accepted; a call to any other is refused whatever the set.",
		Method: put, Path: "/agent-tools", Kind: write, Role: admin, Tag: tag}, s.AgentToolsPut)
}

func registerAlerts(r *ops.Registry, s Alerts) {
	const tag = "alerts"
	ops.Add(r, ops.Op{Name: "alert_settings_get", Summary: "Get the alert settings", Description: "Whether the owner gets a Matrix message when something needs a person, which kinds, the delay, the pause and the quiet hours.",
		Method: get, Path: "/alerts/settings", Kind: read, Role: viewer, Tag: tag}, s.AlertSettingsGet)
	ops.Add(r, ops.Op{Name: "alert_settings_put", Summary: "Change the alert settings", Description: "Replaces the alert settings. A message that the connector refused for the owner room is tried again after this.",
		Method: put, Path: "/alerts/settings", Kind: write, Role: admin, Tag: tag}, s.AlertSettingsPut)
}

func registerPlugins(r *ops.Registry, s Plugins) {
	const tag = "plugins"
	ops.Add(r, ops.Op{Name: "plugin_scan", Summary: "Scan a plugin repository", Description: "Reads a public GitHub repository at a ref: resolves the commit, reads .claude-plugin/plugin.json and the names of skills/*/SKILL.md. More than 50 skills are refused. Stores nothing.",
		Method: post, Path: "/plugins/scan", Kind: read, Role: oper, Tag: tag}, s.PluginScan)
	ops.Add(r, ops.Op{Name: "plugin_add", Summary: "Add a plugin to the catalogue", Description: "Scans the repository at the ref and stores the plugin pinned to the resolved commit. The same repository, commit and path twice is a conflict.",
		Method: post, Path: "/plugins", Kind: write, Role: admin, Tag: tag}, s.PluginAdd)
	ops.Add(r, ops.Op{Name: "plugin_list", Summary: "List the catalogued plugins", Description: "Newest first.",
		Method: get, Path: "/plugins", Kind: read, Role: viewer, Tag: tag}, s.PluginList)
	ops.Add(r, ops.Op{Name: "plugin_get", Summary: "Get a catalogued plugin", Method: get, Path: "/plugins/{id}", Kind: read, Role: viewer, Tag: tag}, s.PluginGet)
	ops.Add(r, ops.Op{Name: "plugin_usage", Summary: "List what uses a plugin", Description: "The AgentTemplates and Agents whose plugin git url and commit match the plugin, read from the cluster.",
		Method: get, Path: "/plugins/{id}/usage", Kind: read, Role: viewer, Tag: tag}, s.PluginUsage)
	ops.Add(r, ops.Op{Name: "plugin_delete", Summary: "Remove a plugin from the catalogue", Description: "Refused with precondition_failed while an AgentTemplate or Agent uses the plugin; the refusal names them.", Method: del, Path: "/plugins/{id}", Kind: destr, Role: admin, Tag: tag}, s.PluginDelete)
}

func registerProjects(r *ops.Registry, s Projects) {
	ops.Add(r, ops.Op{Name: "project_list", Summary: "List the projects", Description: "Every project with its id and title.",
		Method: get, Path: "/projects", Kind: read, Role: viewer, AllowAgent: true, Tag: "projects"}, s.ProjectList)
	ops.Add(r, ops.Op{Name: "project_create", Summary: "Create a console project", Description: "Stores a project created in the console. Its id may not be declared, reserved or taken, and none of its repositories may be listed by a declared project or another console project.",
		Method: post, Path: "/projects", Kind: write, Role: admin, Tag: "projects"}, s.ProjectCreate)
	ops.Add(r, ops.Op{Name: "project_update", Summary: "Change a console project", Description: "Replaces the title and the repositories of a console project. A project declared in code is managed_by_code.",
		Method: put, Path: "/projects/{id}", Kind: write, Role: admin, Tag: "projects"}, s.ProjectUpdate)
	ops.Add(r, ops.Op{Name: "project_delete", Summary: "Delete a console project", Description: "Removes a console project, or the inert console row that a declared id shadows. Its tenants, runs and sessions keep their data.",
		Method: del, Path: "/projects/{id}", Kind: destr, Role: admin, Tag: "projects"}, s.ProjectDelete)
}

func registerTemplateSkills(r *ops.Registry, s TemplateSkillsOps) {
	const tag = "skills"
	ops.Add(r, ops.Op{Name: "template_skills_add", Summary: "Attach skills to a template", Description: "Adds the skills and every skill they need (their published mentions) to an AgentTemplate or to the inline template of an Agent, digest-pinned, in one write. Skills the object has stay. More than 50 skills are refused; a stale resource_version is a conflict.",
		Method: post, Path: "/template-skills/add", Kind: write, Role: admin, AllowAgent: true, Tag: tag}, s.TemplateSkillsAdd)
	ops.Add(r, ops.Op{Name: "template_skills_remove", Summary: "Detach skills from a template", Description: "Removes skills from an AgentTemplate or the inline template of an Agent. A skill that another attached skill needs is refused, naming the dependents, unless with_dependents removes them too.",
		Method: post, Path: "/template-skills/remove", Kind: write, Role: admin, AllowAgent: true, Tag: tag}, s.TemplateSkillsRemove)
	ops.Add(r, ops.Op{Name: "template_skills_list", Summary: "List the skills of templates", Description: "AgentTemplates and Agents with inline skills, each skill with the attached skills that need it (required_by). Ordered by kind and name.",
		Method: get, Path: "/template-skills", Kind: read, Role: admin, AllowAgent: true, Tag: tag}, s.TemplateSkillsList)
}

func registerToolCatalogue(r *ops.Registry, s ToolCatalogueOps) {
	ops.Add(r, ops.Op{Name: "tool_catalogue_list", Summary: "List the tools the system exposes", Description: "The operations of this service (server any-agents, with their former names), the tools every RemoteMCPServer reported as discovered, and, for a server that reported none, the tool names templates bind from it. By server and name.",
		Method: get, Path: "/tool-catalogue", Kind: read, Role: viewer, AllowAgent: true, Tag: "skills"}, s.ToolCatalogueList)
}
