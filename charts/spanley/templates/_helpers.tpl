{{- define "spanley.name" -}}
{{- printf "%s-spanley" .Release.Name | trunc 48 | trimSuffix "-" -}}
{{- end -}}

{{- define "spanley.labels" -}}
app.kubernetes.io/name: spanley
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "spanley.pod" -}}
{{- $v := .root.Values -}}
{{- $role := .role -}}
{{- $tag := default (printf "v%s" .root.Chart.AppVersion) $v.image.tag -}}
{{- $image := printf "%s:%s" $v.image.repository $tag -}}
{{- if $v.image.digest }}{{ $image = printf "%s@%s" $v.image.repository $v.image.digest }}{{ end }}
{{- if not (regexMatch "^https://[a-zA-Z0-9.-]+(:[0-9]+)?$" $v.appUrl) }}{{ fail "appUrl must be an HTTPS origin" }}{{ end -}}
automountServiceAccountToken: false
terminationGracePeriodSeconds: 120
{{- with $v.imagePullSecrets }}
imagePullSecrets:
  {{- toYaml . | nindent 2 }}
{{- end }}
securityContext:
  runAsNonRoot: true
  runAsUser: 10001
  runAsGroup: 10001
  fsGroup: 10001
  seccompProfile:
    type: RuntimeDefault
containers:
  - name: {{ $role }}
    image: {{ $image | quote }}
    imagePullPolicy: {{ $v.image.pullPolicy }}
    command: ["/app/spanley-server"]
    {{- if eq $role "server" }}
    args: ["serve", "--host", "0.0.0.0", "--port", "8000"]
    ports:
      - { name: http, containerPort: 8000 }
    readinessProbe:
      exec:
        command: ["/app/spanley-server", "healthcheck"]
      timeoutSeconds: 5
      periodSeconds: 10
    livenessProbe:
      tcpSocket: { port: http }
      initialDelaySeconds: 30
    {{- else if eq $role "worker" }}
    args: ["queue:work"]
    {{- else if eq $role "scheduler" }}
    args: ["schedule:work"]
    {{- else if eq $role "migrate" }}
    args: ["migrate", "--force"]
    {{- end }}
    envFrom:
      - secretRef:
          name: {{ required "existingSecret is required" $v.existingSecret }}
    env:
      {{- $fixed := dict "APP_URL" $v.appUrl "APP_ENV" "production" "APP_DEBUG" "false" "SESSION_SECURE_COOKIE" "true" "SESSION_DRIVER" "database" "CACHE_STORE" "database" "QUEUE_CONNECTION" "database" "LOG_CHANNEL" "stderr" }}
      {{- range $k,$val := merge $fixed $v.extraEnv }}
      - name: {{ $k | quote }}
        value: {{ $val | toString | quote }}
      {{- end }}
    securityContext:
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      capabilities:
        drop: ["ALL"]
    resources:
      {{- toYaml $v.resources | nindent 6 }}
    volumeMounts:
      - { name: tmp, mountPath: /tmp }
      - { name: storage, mountPath: /app/storage }
volumes:
  - name: tmp
    emptyDir: {}
  - name: storage
    {{- if $v.storageClaim }}
    persistentVolumeClaim:
      claimName: {{ $v.storageClaim | quote }}
    {{- else }}
    emptyDir: {}
    {{- end }}
{{- end -}}
