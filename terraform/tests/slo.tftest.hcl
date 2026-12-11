# The team's rules for an SLO, as checks on the plan. Offline: the mock provider needs no
# credentials and calls no API.   Run: terraform init -backend=false && terraform test
mock_provider "grafana" {}

variables {
  grafana_url   = "https://example.grafana.net"
  grafana_token = "test"
}

run "slo_rules" {
  command = plan

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      slo.query[0].type == "ratio"
    ])
    error_message = "An indicator is good requests over all requests (a ratio), never an average."
  }

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      startswith(slo.query[0].ratio[0].total_metric, "traefik_service_")
    ])
    error_message = "Count requests at the edge proxy, not in the application."
  }

  assert {
    condition = (
      grafana_slo.bookings_availability.query[0].ratio[0].success_metric ==
      replace(grafana_slo.bookings_availability.query[0].ratio[0].total_metric, "}", ", code!~\"5..\"}")
    )
    error_message = "Availability: the good requests must be the total requests minus the 5xx, on the same selector."
  }

  assert {
    condition = (
      replace(replace(grafana_slo.bookings_latency.query[0].ratio[0].success_metric, "_bucket{", "_count{"), ", le=\"0.3\"}", "}") ==
      grafana_slo.bookings_latency.query[0].ratio[0].total_metric
    )
    error_message = "Latency: the fast requests and the total must come from the same histogram and the same selector."
  }

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      slo.objectives[0].value >= 0.95 && slo.objectives[0].value <= 0.999
    ])
    error_message = "An objective outside 95% to 99.9% needs a decision by the team: change this test in the same pull request."
  }

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      contains(["7d", "14d", "28d"], slo.objectives[0].window)
    ])
    error_message = "The window is a whole number of weeks."
  }

  assert {
    condition     = grafana_slo.bookings_availability.objectives[0].window == grafana_slo.bookings_latency.objectives[0].window
    error_message = "Every SLO of the service uses the same window, so that budgets can be compared."
  }

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      length(slo.alerting) == 1 && length(slo.alerting[0].fastburn) == 1 && length(slo.alerting[0].slowburn) == 1
    ])
    error_message = "Every SLO has a fast-burn and a slow-burn alert: an objective nobody is told about is a dashboard."
  }

  assert {
    condition = alltrue([
      for slo in [grafana_slo.bookings_availability, grafana_slo.bookings_latency] :
      length(slo.description) >= 40
    ])
    error_message = "The description says where requests are counted and what a failure is."
  }
}
