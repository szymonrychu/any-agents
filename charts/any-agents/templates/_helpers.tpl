{{- define "any-agents.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "any-agents.labels" -}}
app.kubernetes.io/name: {{ .root.Chart.Name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "any-agents.selectorLabels" -}}
app.kubernetes.io/name: {{ .root.Chart.Name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "any-agents.image" -}}
{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- end -}}

{{- /* The env shared by both deployments: logging, the database, kagent and the namespaces. */ -}}
{{- define "any-agents.commonEnv" -}}
- name: ANY_AGENTS_LOG_LEVEL
  value: {{ .Values.log.level | quote }}
- name: ANY_AGENTS_LOG_FORMAT
  value: {{ .Values.log.format | quote }}
- name: ANY_AGENTS_NAMESPACE
  value: {{ .Release.Namespace | quote }}
- name: ANY_AGENTS_AGENT_NAMESPACE
  value: {{ .Values.rbac.kagentNamespace | quote }}
{{- if .Values.projectsReserved }}
- name: ANY_AGENTS_PROJECTS_RESERVED
  value: {{ join "," .Values.projectsReserved | quote }}
{{- end }}
{{- with .Values.kagent.url }}
- name: ANY_AGENTS_KAGENT_URL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.kagent.ca }}
- name: ANY_AGENTS_KAGENT_CA
  value: {{ . | quote }}
{{- end }}
{{- with .Values.database.existingSecret.name }}
- name: ANY_AGENTS_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ $.Values.database.existingSecret.key }}
{{- end }}
{{- with .Values.database.file }}
- name: ANY_AGENTS_DATABASE_FILE
  value: {{ . | quote }}
{{- end }}
{{- end -}}

{{- /* Optional settings: an empty value leaves the service default alone. */ -}}
{{- define "any-agents.serverEnv" -}}
{{- $v := .Values -}}
{{- $opt := dict
  "ANY_AGENTS_OWNER_ISSUER" $v.owner.issuer
  "ANY_AGENTS_OWNER_SUBJECT" $v.owner.subject
  "ANY_AGENTS_AGENTSFILE" $v.agentsFile
  "ANY_AGENTS_LIMITS_QUIET" $v.limits.quiet
  "ANY_AGENTS_LIMITS_MAX" $v.limits.max
  "ANY_AGENTS_LIMITS_SILENT" $v.limits.silent
  "ANY_AGENTS_LIMITS_BACKOFF" $v.limits.backoff
  "ANY_AGENTS_LIMITS_ATTEMPTS" (toString $v.limits.attempts)
  "ANY_AGENTS_LIMITS_LEASE" $v.limits.lease
  "ANY_AGENTS_LIMITS_START" $v.limits.start
  "ANY_AGENTS_LIMITS_POLL" $v.limits.poll
  "ANY_AGENTS_RETENTION_EVENTS" $v.retention.events
  "ANY_AGENTS_RETENTION_AUDIT" $v.retention.audit
  "ANY_AGENTS_RETENTION_KEYS" $v.retention.keys
  "ANY_AGENTS_RETENTION_VISITS" $v.retention.visits
  "ANY_AGENTS_RETENTION_QUOTAS" $v.retention.quotas
  "ANY_AGENTS_RETENTION_TRANSCRIPTS" $v.retention.transcripts
  "ANY_AGENTS_RETENTION_DELIVERIES" $v.retention.deliveries
  "ANY_AGENTS_RETENTION_RUNS" $v.retention.runs
  "ANY_AGENTS_PUBLIC_URL" $v.publicUrl
  "ANY_AGENTS_SECRET_DISCOVERY_NAMESPACES" (join "," $v.secretDiscovery.namespaces)
  "ANY_AGENTS_WEBHOOK_PUBLIC_URL" $v.webhook.publicUrl
  "ANY_AGENTS_AUTH_MODE" $v.auth.mode
  "ANY_AGENTS_AUTH_ISSUER" $v.auth.issuer
  "ANY_AGENTS_AUTH_CLIENT_ID" $v.auth.clientId
  "ANY_AGENTS_AUTH_AUDIENCES" (join "," $v.auth.audiences)
  "ANY_AGENTS_AUTH_CLIENTS" (join "," $v.auth.clients)
  "ANY_AGENTS_AUTH_SERVICE_ACCOUNTS" (join "," $v.auth.serviceAccounts)
  "ANY_AGENTS_AUTH_GROUPS_CLAIM" $v.auth.groupsClaim
  "ANY_AGENTS_AUTH_VIEWER_GROUPS" (join "," $v.auth.viewerGroups)
  "ANY_AGENTS_AUTH_OPERATOR_GROUPS" (join "," $v.auth.operatorGroups)
  "ANY_AGENTS_AUTH_ADMIN_GROUPS" (join "," $v.auth.adminGroups)
  "ANY_AGENTS_AUTH_AGENT_AUDIENCE" $v.auth.agentAudience
  "ANY_AGENTS_AUTH_TRUSTED_ORIGINS" (join "," $v.auth.trustedOrigins)
  "ANY_AGENTS_MATRIX_URL" $v.matrix.url
  "ANY_AGENTS_MATRIX_AGENTS" (join "," $v.matrix.agents)
  "ANY_AGENTS_UPSTREAMS_RAG" $v.upstreams.rag
  "ANY_AGENTS_UPSTREAMS_SDD" $v.upstreams.sdd
  "ANY_AGENTS_UPSTREAMS_SKILLS" $v.upstreams.skills
  "ANY_AGENTS_UPSTREAMS_MESSAGES" $v.upstreams.messages
  "ANY_AGENTS_UPSTREAM_VIEWS_RAG" $v.upstreamViews.rag
  "ANY_AGENTS_UPSTREAM_VIEWS_SDD" $v.upstreamViews.sdd
  "ANY_AGENTS_UPSTREAM_VIEWS_SKILLS" $v.upstreamViews.skills
  "ANY_AGENTS_UPSTREAM_VIEWS_MESSAGES" $v.upstreamViews.messages -}}
{{- if $v.matrix.url }}
{{- $_ := set $opt "ANY_AGENTS_MATRIX_TOKEN_FILE" "/var/run/secrets/matrix-connector/token" }}
{{- end }}
{{- if $v.startPaused }}
{{- $_ := set $opt "ANY_AGENTS_START_PAUSED" "true" }}
{{- end }}
{{- if $v.agents }}
{{- $_ := set $opt "ANY_AGENTS_AGENTS" (toJson $v.agents) }}
{{- end }}
{{- if $v.projects }}
{{- $_ := set $opt "ANY_AGENTS_PROJECTS" (toJson $v.projects) }}
{{- end }}
{{- if $v.global.agents }}
{{- $_ := set $opt "ANY_AGENTS_GLOBAL" (toJson $v.global) }}
{{- end }}
{{- if $v.agentStarts }}
{{- $_ := set $opt "ANY_AGENTS_AGENT_STARTS" (toJson $v.agentStarts) }}
{{- end }}
{{- if $v.agentFanout }}
{{- $_ := set $opt "ANY_AGENTS_AGENT_FANOUT" (join "," $v.agentFanout) }}
{{- end }}
{{- if $v.agentReads }}
{{- $_ := set $opt "ANY_AGENTS_AGENT_READS" (toJson $v.agentReads) }}
{{- end }}
{{- if $v.usage.prices }}
{{- $_ := set $opt "ANY_AGENTS_USAGE_PRICES" (toJson $v.usage.prices) }}
{{- end }}
{{- $_ := set $opt "ANY_AGENTS_AGENT_STARTS_DEPTH" (toString $v.agentStartsDepth) }}
{{- if $v.limits.agent }}
{{- $_ := set $opt "ANY_AGENTS_LIMITS_AGENT" (toJson $v.limits.agent) }}
{{- end }}
{{- if $v.limits.quota }}
{{- $_ := set $opt "ANY_AGENTS_LIMITS_QUOTA" (toJson $v.limits.quota) }}
{{- end }}
{{- range $name := keys $opt | sortAlpha }}
{{- $val := get $opt $name }}
{{- if $val }}
- name: {{ $name }}
  value: {{ $val | quote }}
{{- end }}
{{- end }}
{{- end -}}

{{- /* One egress rule per entry: "to" empty means any destination, on the listed ports only. */ -}}
{{- define "any-agents.egressRule" -}}
- {{- with .to }}
  to:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with .ports }}
  ports:
    {{- range . }}
    - protocol: {{ .protocol | default "TCP" }}
      port: {{ .port }}
    {{- end }}
  {{- end }}
{{- end -}}

{{- /* The shared key of the calls from the server to the gate: the same Secret key in both. */ -}}
{{- define "any-agents.gateKeyEnv" -}}
{{- with .Values.gateKey.existingSecret.name }}
- name: ANY_AGENTS_GATE_KEY
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ $.Values.gateKey.existingSecret.key }}
{{- end }}
{{- end -}}
