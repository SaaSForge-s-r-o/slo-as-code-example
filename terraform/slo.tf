# The two SLOs of the bookings API. Grafana generates the recording rules, the alerts and a
# dashboard from each definition; prometheus/rules/slo-bookings.yaml is the same thing
# written by hand, for the local demo.

locals {
  # Counted at Traefik, the edge: when the API is down Traefik still answers 502, and the
  # API's own metrics would only fall silent.
  edge_selector = "service=\"bookings@file\""

  # One rolling window for every SLO, in whole weeks.
  slo_window = "28d"
}

resource "grafana_folder" "slo" {
  title = "SLOs: bookings"
}

resource "grafana_slo" "bookings_availability" {
  name        = "Bookings API availability"
  description = "Share of requests to the bookings API, counted at the edge proxy (Traefik), that did not end in a 5xx."
  folder_uid  = grafana_folder.slo.uid

  query {
    type = "ratio"
    ratio {
      success_metric = "traefik_service_requests_total{${local.edge_selector}, code!~\"5..\"}"
      total_metric   = "traefik_service_requests_total{${local.edge_selector}}"
    }
  }

  objectives {
    value  = 0.995
    window = local.slo_window
  }

  destination_datasource {
    uid = var.prometheus_datasource_uid
  }

  label {
    key   = "service"
    value = "bookings-api"
  }

  alerting {
    fastburn {
      annotation {
        key   = "name"
        value = "Bookings API availability: the error budget is burning fast"
      }
      annotation {
        key   = "description"
        value = "At this rate the error budget is gone within days. Act now."
      }
    }

    slowburn {
      annotation {
        key   = "name"
        value = "Bookings API availability: the error budget is burning slowly"
      }
      annotation {
        key   = "description"
        value = "Nobody needs to wake up; look at it on the next working day."
      }
    }
  }
}

resource "grafana_slo" "bookings_latency" {
  name        = "Bookings API latency"
  description = "Share of requests to the bookings API, timed at the edge proxy (Traefik), that were answered within 300 ms."
  folder_uid  = grafana_folder.slo.uid

  query {
    type = "ratio"
    ratio {
      # 0.3 is a bucket boundary of Traefik's histogram: see --metrics.prometheus.buckets in compose.yaml.
      success_metric = "traefik_service_request_duration_seconds_bucket{${local.edge_selector}, le=\"0.3\"}"
      total_metric   = "traefik_service_request_duration_seconds_count{${local.edge_selector}}"
    }
  }

  objectives {
    value  = 0.99
    window = local.slo_window
  }

  destination_datasource {
    uid = var.prometheus_datasource_uid
  }

  label {
    key   = "service"
    value = "bookings-api"
  }

  alerting {
    fastburn {
      annotation {
        key   = "name"
        value = "Bookings API latency: the error budget is burning fast"
      }
      annotation {
        key   = "description"
        value = "At this rate the error budget is gone within days. Act now."
      }
    }

    slowburn {
      annotation {
        key   = "name"
        value = "Bookings API latency: the error budget is burning slowly"
      }
      annotation {
        key   = "description"
        value = "Nobody needs to wake up; look at it on the next working day."
      }
    }
  }
}

output "slo_uuids" {
  description = "UUID of each SLO, for `gcx slo definitions status <uuid>`"
  value = {
    availability = grafana_slo.bookings_availability.id
    latency      = grafana_slo.bookings_latency.id
  }
}
