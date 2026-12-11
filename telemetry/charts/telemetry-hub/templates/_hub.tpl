{{/* The image tag a release packages. A chart used from a checkout must set telemetryHub.image.tag. */}}
{{- define "telemetry-hub.version" -}}unreleased{{- end -}}

{{- define "telemetry-hub.name" -}}
{{- printf "%s-telemetry" .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "telemetry-hub.labels" -}}
app.kubernetes.io/name: telemetry-hub
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{/* telemetry-hub.endpoint is the URL an app's pods set as OTEL_EXPORTER_OTLP_ENDPOINT. */}}
{{- define "telemetry-hub.endpoint" -}}
{{- printf "http://%s:4318" (include "telemetry-hub.name" .) -}}
{{- end -}}

{{- define "telemetry-hub.deployment" -}}
{{- $v := .Values.telemetryHub | default dict -}}
{{- $image := $v.image | default dict -}}
{{- $tag := $image.tag | default (include "telemetry-hub.version" .) -}}
{{- if eq $tag "unreleased" -}}
{{- fail "telemetryHub.image.tag: this telemetry-hub chart came from a checkout, so set the otelhub image's tag" -}}
{{- end -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "telemetry-hub.name" . }}
  labels:
    {{- include "telemetry-hub.labels" . | nindent 4 }}
spec:
  replicas: 1
  selector:
    matchLabels:
      {{- include "telemetry-hub.labels" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "telemetry-hub.labels" . | nindent 8 }}
    spec:
      securityContext:
        {{- toYaml ($v.podSecurityContext | default (dict "runAsNonRoot" true)) | nindent 8 }}
      containers:
        - name: otelhub
          image: {{ printf "%s:%s" ($image.repository | default "ghcr.io/panyam/goapplib-otelhub") $tag | quote }}
          {{- with $v.command }}
          command:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          args:
            - --listen=:4318
            - --tap=:9464
            {{- with $v.upstream }}
            - --upstream={{ . }}
            {{- end }}
            {{- range $k, $val := $v.upstreamHeaders }}
            - --upstream-header={{ $k }}={{ $val }}
            {{- end }}
          {{- with $v.upstreamHeadersSecret }}
          env:
            - name: OTELHUB_UPSTREAM_HEADERS
              valueFrom:
                secretKeyRef:
                  name: {{ required "telemetryHub.upstreamHeadersSecret.name" .name }}
                  key: {{ required "telemetryHub.upstreamHeadersSecret.key" .key }}
          {{- end }}
          ports:
            - name: otlp-http
              containerPort: 4318
            - name: tap
              containerPort: 9464
          readinessProbe:
            httpGet:
              path: /healthz
              port: otlp-http
          livenessProbe:
            httpGet:
              path: /healthz
              port: otlp-http
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          resources:
            {{- toYaml ($v.resources | default (dict "requests" (dict "cpu" "50m" "memory" "64Mi") "limits" (dict "memory" "256Mi"))) | nindent 12 }}
      {{- with $v.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $v.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end -}}

{{- define "telemetry-hub.service" -}}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "telemetry-hub.name" . }}
  labels:
    {{- include "telemetry-hub.labels" . | nindent 4 }}
spec:
  selector:
    {{- include "telemetry-hub.labels" . | nindent 4 }}
  ports:
    - name: otlp-http
      port: 4318
      targetPort: otlp-http
    - name: tap
      port: 9464
      targetPort: tap
{{- end -}}
