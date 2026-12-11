# SLOs as code: a runnable example

A small bookings API with two service level objectives (SLOs), declared in code, tested, and
proven with a fire drill. It runs on your machine with Docker; Grafana Cloud is optional.

It accompanies the series "SLOs as Code" on [saasforge.cz](https://saasforge.cz/blog/). Each
post links to the commit it was checked against.

## What is in it

| SLO | Good events / all events | Objective | Measured at |
| --- | --- | --- | --- |
| Availability | responses that are not 5xx / all responses | 99.5% over 28 days | Traefik, the edge proxy |
| Latency | responses within 300 ms / all responses | 99% over 28 days | Traefik, the edge proxy |

| Directory | What it holds |
| --- | --- |
| `app/` | The bookings API. It can be told to fail or to be slow. Also the load generator. |
| `traefik/` | The edge proxy's route. Its request counter and duration histogram are the only metrics the SLOs read. |
| `prometheus/rules/` | Both SLOs as Prometheus rules: error ratios, budgets, burn-rate alerts. |
| `prometheus/tests/` | Simulated outages for those rules, run by `promtool`. |
| `terraform/` | The same two SLOs as `grafana_slo` resources for Grafana Cloud, with an offline test. |
| `alloy/` | Sends three metric names, and nothing else, to Grafana Cloud. |
| `scripts/check.sh` | Every offline check. CI runs exactly this. |
| `scripts/drill.sh` | The fire drill: break the API, wait for the page, repair it. |

## Run it locally

You need Docker. Nothing leaves your machine.

```bash
docker compose up -d --build
```

| Address | What |
| --- | --- |
| http://localhost:18080/bookings | the API, through Traefik |
| http://localhost:19090/alerts | Prometheus: the SLO alerts |
| http://localhost:18081/fault | fault controls |

The load generator sends 5 requests a second. Look at the error ratio of both SLOs:

```bash
curl -s 'localhost:19090/api/v1/query?query=slo:error_ratio:rate5m' | jq '.data.result[] | [.metric.slo, .value[1]]'
```

## Break it on purpose

```bash
scripts/drill.sh                              # every request fails
scripts/drill.sh error_rate=0.2               # 20% fail: pages later
scripts/drill.sh "delay_rate=1&delay_ms=800"  # every request is slow: the latency SLO pages
```

The drill injects the fault, waits until `SLOBudgetBurningFast` fires, clears the fault and
waits until the alert ends. It prints how long each step took. No Alertmanager is attached,
so nobody is notified: the alert is only shown in Prometheus.

You can also set a fault by hand. A parameter that is left out is set to zero:

```bash
curl -X PUT 'localhost:18081/fault?error_rate=0.05'   # 5% of requests fail
curl -X PUT 'localhost:18081/fault'                   # healthy again
```

### What to expect

On a stack that has run for more than six hours, a total outage pages after about 6
minutes: 4 minutes until 2% of the 28-day budget is spent, then 2 minutes of `for`. If the
outage was shorter than ten minutes, the page ends about 5 minutes after the repair, when
the 5-minute window is clean again. A longer outage has spent 5% of the budget within six
hours; the page then stays until the errors have left the 30-minute window, by design.

A young stack behaves differently, and it is worth knowing why:

- **It pages sooner.** The one-hour window holds little healthy traffic, so the same errors
  are a larger share of it. Our first drill, one minute after `docker compose up`, paged
  after 181 seconds.
- **It keeps paging longer.** The six-hour window holds little else than the outage, so
  three minutes of errors already look like 5% of the budget in six hours. The page ends
  about 30 minutes after the repair.
- **The slow-burn alert goes pending too.** The one-day and three-day windows are nearly
  empty, for the same reason.

All three effects disappear as the windows fill. `prometheus/tests/` shows the behaviour
with two days of healthy history, which is what the thresholds are designed for.

## Check everything offline

```bash
scripts/check.sh
```

It runs the service's unit tests, the syntax check and the simulated scenarios of the rules,
`terraform validate` and `terraform test` against a mock provider, and the Compose and Alloy
configuration. It needs `go`, `promtool`, `terraform` 1.7 or later and `docker`, and no
credentials.

The scenarios in `prometheus/tests/slo-bookings.test.yaml` are the readable specification of
the alerts:

| Scenario | Result |
| --- | --- |
| Healthy traffic | No alert. The error ratio is 0, not absent. |
| Total outage | Pages within ten minutes, not within three. |
| One-minute blip | Pages nobody and opens no ticket. |
| 2% of requests fail for a day | Opens a ticket within a day and never pages. |
| Every response is slow but succeeds | Pages on latency only. |
| A six-minute outage ends | The page ends within ten minutes. |
| A twenty-minute outage ends | The page stays for up to half an hour, by design. |

## Why the alert factors are not 14.4 and 6

The well-known factors 14.4, 6, 3 and 1 come from the
[SRE Workbook](https://sre.google/workbook/alerting-on-slos/) and assume a 30-day period. The
factor is the share of the budget spent, times the period, divided by the window. This
example uses 28 days (672 hours), so its factors are 13.44, 5.6, 2.8 and 0.9333. The
derivation is in the header of `prometheus/rules/slo-bookings.yaml`.

## Send it to Grafana Cloud

**Not verified yet.** The Terraform passes `terraform validate` and its offline test, and the
Alloy configuration parses, but neither has been applied to a Grafana Cloud stack. This
section will be completed, with real output, when that has been done.

1. Copy `.env.example` to `.env` and fill in the three values of your stack.
2. `docker compose --profile cloud up -d --build` starts Alloy next to the local demo.
3. In `terraform/`: set `TF_VAR_grafana_url` and `TF_VAR_grafana_token`, then
   `terraform init`, `terraform plan`, `terraform apply`.

Alloy sends only what the SLOs read. Traefik exports 88 series in this demo; the keep-list
lets 28 through. On Grafana Cloud's Free plan, which includes 10,000 active series, that
difference is the whole game. The SLO feature adds recorded series of its own; how many will
be stated here once it has been measured.

## Licence

[MIT](LICENSE). Copyright (c) 2026 SaaSForge s.r.o.
