{{/*
Expand the name of the chart.
*/}}
{{- define "oomwatcher.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "oomwatcher.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "oomwatcher.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "oomwatcher.labels" -}}
helm.sh/chart: {{ include "oomwatcher.chart" . }}
{{ include "oomwatcher.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "oomwatcher.selectorLabels" -}}
app.kubernetes.io/name: {{ include "oomwatcher.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Dump server labels
*/}}
{{- define "oomwatcher.dumpserver.labels" -}}
helm.sh/chart: {{ include "oomwatcher.chart" . }}
{{ include "oomwatcher.dumpserver.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Dump server selector labels
*/}}
{{- define "oomwatcher.dumpserver.selectorLabels" -}}
app.kubernetes.io/name: {{ include "oomwatcher.name" . }}-dumpserver
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: dumpserver
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "oomwatcher.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "oomwatcher.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
PVC name
*/}}
{{- define "oomwatcher.pvcName" -}}
{{- if .Values.persistence.existingClaim }}
{{- .Values.persistence.existingClaim }}
{{- else }}
{{- include "oomwatcher.fullname" . }}-dumps
{{- end }}
{{- end }}

{{/*
OOM Watcher sidecar container template
This can be included in other deployments
*/}}
{{- define "oomwatcher.sidecar" -}}
- name: oomwatcher
  image: "{{ .Values.oomwatcher.image.repository }}:{{ .Values.oomwatcher.image.tag }}"
  imagePullPolicy: {{ .Values.oomwatcher.image.pullPolicy }}
  env:
    - name: PPROF_URL
      value: {{ .Values.oomwatcher.pprofUrl | quote }}
    - name: DUMP_SERVER_URL
      value: "http://{{ include "oomwatcher.fullname" . }}-dumpserver"
    - name: MEMORY_THRESHOLD
      value: {{ .Values.oomwatcher.memoryThreshold | quote }}
    - name: POLL_INTERVAL
      value: {{ .Values.oomwatcher.pollInterval | quote }}
    - name: COOLDOWN_PERIOD
      value: {{ .Values.oomwatcher.cooldownPeriod | quote }}
    - name: POD_NAME
      valueFrom:
        fieldRef:
          fieldPath: metadata.name
    - name: POD_UID
      valueFrom:
        fieldRef:
          fieldPath: metadata.uid
    - name: NAMESPACE
      valueFrom:
        fieldRef:
          fieldPath: metadata.namespace
  resources:
    {{- toYaml .Values.oomwatcher.resources | nindent 4 }}
  securityContext:
    readOnlyRootFilesystem: true
  volumeMounts:
    - name: host-cgroup
      mountPath: /host-cgroup
      readOnly: true
{{- end }}

{{/*
Volumes required for OOM Watcher sidecar
*/}}
{{- define "oomwatcher.sidecar.volumes" -}}
- name: host-cgroup
  hostPath:
    path: /sys/fs/cgroup
    type: Directory
{{- end }}
