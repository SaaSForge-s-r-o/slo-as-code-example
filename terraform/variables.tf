variable "grafana_url" {
  type        = string
  description = "URL of the Grafana instance, for example https://example.grafana.net"
}

variable "grafana_token" {
  type        = string
  sensitive   = true
  description = "Service account token. Set it as TF_VAR_grafana_token; never write it to a file."
}

variable "prometheus_datasource_uid" {
  type        = string
  default     = "grafanacloud-prom"
  description = "UID of the Prometheus data source that receives the metrics: `gcx datasources list --type prometheus`"
}
