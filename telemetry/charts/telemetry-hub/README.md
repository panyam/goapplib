# telemetry-hub

A Helm library chart that adds goapplib's telemetry hub (`otelhub`) to an app's chart. Every pod
pushes OTLP/HTTP to the hub, and one port-forward to the hub's tap shows every pod.

Add the chart as a dependency, then include its two templates:

```yaml
# Chart.yaml
dependencies:
  - name: telemetry-hub
    version: 0.8.27
    repository: oci://ghcr.io/panyam/charts
```

```yaml
# templates/telemetry-hub.yaml
{{- if (.Values.telemetryHub | default dict).enabled }}
{{ include "telemetry-hub.deployment" . }}
---
{{ include "telemetry-hub.service" . }}
{{- end }}
```

Point the app's pods at the hub with
`OTEL_EXPORTER_OTLP_ENDPOINT={{ include "telemetry-hub.endpoint" . }}`.

The templates read `.Values.telemetryHub`:

| Key | Default | Meaning |
|---|---|---|
| `image.repository` | `ghcr.io/panyam/goapplib-otelhub` | |
| `image.tag` | the chart's version, as `vX.Y.Z` | |
| `upstream` | none | an OTLP/HTTP collector to forward every body to |
| `upstreamHeaders` | none | a map of headers for each forwarded post |
| `upstreamHeadersSecret.name`, `.key` | none | a Secret key holding `k1=v1,k2=v2` headers, such as an API key |
| `command` | the image's entrypoint | the container's command and leading arguments, such as `[notes, telemetry, hub]` to run the hub from an app's own image |
| `podSecurityContext` | `runAsNonRoot: true` | the pod's securityContext; an image whose `USER` is a name needs `runAsUser` too |
| `resources` | 50m CPU and 64Mi requested, 256Mi limit | |
| `nodeSelector`, `tolerations` | none | |

The hub runs one replica, since a second would split the pods' pushes across two taps.

Then `kubectl port-forward svc/<release>-telemetry 9464` and
`<app> telemetry tap --server http://localhost:9464` show every pod.

To run the hub from the app's own image, so a registry that approves images one at a time takes one,
set `image` to the app's, `command` to `[<app>, telemetry, hub]`, and `podSecurityContext` to the
uid the app's image runs as. The app mounts `telemetrycli.Command`, which provides `telemetry hub`.
