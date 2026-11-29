# httpfin: see what actually reached your API

[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![Nginx](https://img.shields.io/badge/Nginx-1.28.3-009639?logo=nginx&logoColor=white)](Dockerfile)
[![Alpine](https://img.shields.io/badge/Alpine-3.23-0D597F?logo=alpinelinux&logoColor=white)](Dockerfile)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml)
[![CI](https://github.com/rbelshevitz/httpfin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/rbelshevitz/httpfin/actions/workflows/ci.yml)

> **The test passed. The API disagreed. See what actually arrived.**

`httpfin` is a small diagnostic station for an API edge. Put it beside the
entry point, send the same request from different clients, and see what the
edge actually received: client, User-Agent, route, status, timing, HTTP
protocol, and the TLS fields visible at that point.

It turns “works in the browser, fails in the SDK” into a short comparison
instead of a long argument. Compare browsers, SDKs, proxies, ingress changes,
and reference traffic from `curl-impersonate` at the same observation point.

## What httpfin can see

```mermaid
flowchart LR
    C[Client]
    N[Nginx / Go TLS]
    A[Application]
    H["HTTP level<br/>method · URL · status · UA · IP · timing · bytes"]
    T["TLS edge<br/>version · SNI · ALPN"]

    C -->|TLS + HTTP| N
    N -->|HTTP| A
    N --> H
    N --> T

    classDef current fill:#eaf6ee,stroke:#2f7d4a,color:#123b21
    class H,T current
```

The shown levels are available in the current product.

For most QA and API-client tests, the current HTTP observations plus the TLS
edge fields are sufficient: request, client, User-Agent, profile, status,
timing, bytes, TLS version, SNI, ALPN, and protocol.

## Why it is useful

When an API behaves unexpectedly, the response body is only half the story.
`httpfin` puts the request on the bench: who sent it, where it went, which
User-Agent it declared, what profile was inferred, which TLS signals were
visible, and what changed from the previous request.

That helps separate an API bug from a browser, SDK, proxy, TLS, or Nginx
change. The same observation is available as JSON, a compact UI, and a report
that QA, developers, and DevOps can attach to an investigation.

## What makes httpfin different?

`httpfin` is not trying to replace access logs, metrics, or a WAF. Its distinct
use is a reproducible client comparison at the ingress boundary:

- send the same scenario from real browsers, SDK-style clients, `curl`, or
  Postman through one edge;
- compare the declared User-Agent with the client profile and the HTTP/TLS
  signals that actually reached that edge;
- see the status, latency, route, response size, and changes from the previous
  observation together, with a request ID that can be followed into the
  report.

That closes the gap between “the client says it sent this” and “the API edge
received that”. The Docker client polygon makes the comparison repeatable,
while the Nginx module lets the same view be used beside a real ingress. The
profiles and TLS signals are diagnostic evidence, not proof of client identity.

### How mobile clients are detected

Each observation can show a device class (`mobile`, `tablet`, or `desktop`),
platform, signal source, and confidence. The classifier combines the
User-Agent with Client Hints: `Sec-CH-UA-Mobile`, `Sec-CH-UA-Platform`, and,
when a client sends them after `Accept-CH`, `Sec-CH-UA-Model` and
`Sec-CH-UA-Form-Factors`. For iOS, the User-Agent is usually the main signal;
Chromium on Android can provide both signal types.

This is diagnostic classification, not proof of physical hardware. A browser
can spoof its User-Agent, run in emulation, or omit Client Hints. The UI keeps
the signal source and confidence next to the badge, and conflicting signals are
marked with low confidence.

## Do you need the Nginx module?

Use the module when Nginx is the entry point that terminates TLS and proxies
traffic to the application. It sends each completed request to the Go
collector, including the client address, URL, User-Agent, status, timing,
response size, protocol, TLS version, SNI, and ALPN when available.

The module is not required when `httpfin` itself receives the traffic:

- `go-http` — direct HTTP observation on port `8080`;
- `go-tls` — direct HTTPS observation with TLS and SNI/ALPN fields;
- Nginx termination — Nginx module plus the Go collector.

Choose the first two modes for a local client test or a dedicated diagnostic
listener. Choose the Nginx mode to observe the traffic that actually enters an
existing Nginx-based API edge.

## Five steps to your first observation

This is the shortest path to a first observation through the Docker stand. It
does not require Nginx to be installed on the host.

1. If needed, set a password in `.env` next to `docker-compose.yml`:

   ```dotenv
   HTTPFIN_AUTH_USER=operator
   HTTPFIN_AUTH_PASSWORD=replace-with-a-long-random-password
   ```

   If you set a password, add
   `-u 'operator:replace-with-a-long-random-password'` to the `curl` commands.

2. Start the stand:

   ```bash
   docker compose up --build -d
   ```

3. Send the first request through the Nginx TLS entry point:

   ```bash
   curl -k --resolve inspector.example.test:8443:127.0.0.1 \
     --retry 10 --retry-connrefused \
     https://inspector.example.test:8443/app/api/catalog
   ```

4. Open the status page: <https://inspector.example.test:8443/>.

5. Save a report for investigation or an incident ticket:

   ```bash
   curl -k --resolve inspector.example.test:8443:127.0.0.1 \
     https://inspector.example.test:8443/api/report > httpfin-report.txt
   ```

For the full browser and API-client run, continue with the diagnostic polygon
section below.

## Detailed deployment: useful production mode

Send application traffic through Nginx with the `httpfin` module enabled. Nginx
remains the data-plane proxy; the Go collector receives observations and serves
the UI and reports.

### Run with environment variables

In the first terminal, start the collector on a private address:

```bash
httpfin_addr=127.0.0.1:8080 \
httpfin_socket=/run/httpfin/events.sock \
go run ./cmd/httpfin
```

When the dashboard or API is exposed beyond loopback, protect it with Basic
Auth. `/healthz` remains public for probes:

```bash
httpfin_auth_user=operator \
httpfin_auth_password='use-a-long-secret' \
httpfin_addr=127.0.0.1:8080 \
go run ./cmd/httpfin
```

Use HTTPS or a private network for the collector; Basic Auth is not a
replacement for transport encryption.

The environment variables are convenient for Docker Compose, systemd, and
secrets. Available variables:

| Variable | Default |
|---|---|
| `httpfin_addr` | `127.0.0.1:8080` |
| `httpfin_tls_addr` | `:8443` |
| `httpfin_tls_cert` | HTTPS disabled |
| `httpfin_tls_key` | HTTPS disabled |
| `httpfin_socket` | not created; required for the Nginx module |
| `httpfin_auth_user` | authentication disabled |
| `httpfin_auth_password` | authentication disabled |
| `httpfin_demo` | disabled; set to `1` to enable |
| `httpfin_test_endpoint` | disabled; set to `1` to enable |

Prefer an environment variable, a systemd environment file, or a Docker secret
for passwords. A password passed as a command-line argument may be visible in
process listings and startup logs.

The variable names are `httpfin_auth_user` and `httpfin_auth_password`. For
Docker Compose, put the values in a local `.env` file next to
`docker-compose.yml` (do not commit it):

```dotenv
HTTPFIN_AUTH_USER=operator
HTTPFIN_AUTH_PASSWORD=replace-with-a-long-random-password
```

Then start the container normally:

```bash
docker compose up -d --build
```

### Run with command-line flags

Command-line flags are convenient for one-off runs and systemd units. Their
precedence is: flag, environment variable, then default.

```bash
./httpfin \
  -addr 127.0.0.1:8080 \
  -socket /run/httpfin/events.sock \
  -auth-user operator \
  -auth-password 'use-a-long-secret'
```

Run `./httpfin -h` for the complete list. The available flags are:

#### Available flags

| Flag | Default |
|---|---|
| `-addr` | `127.0.0.1:8080` |
| `-tls-addr` | `:8443` |
| `-tls-cert` | HTTPS disabled |
| `-tls-key` | HTTPS disabled |
| `-socket` | not created; required for the Nginx module |
| `-auth-user` | authentication disabled |
| `-auth-password` | authentication disabled |
| `-demo` | disabled |
| `-test-endpoint` | disabled |

Check the protected API with:

```bash
curl -k -i https://inspector.example.test:8443/api/connections
curl -k -u 'operator:replace-with-a-long-random-password' \
  https://inspector.example.test:8443/api/connections
curl -k -i https://inspector.example.test:8443/healthz
```

The expected status codes are `401`, `200`, and `204` respectively. For a
systemd installation, set the same two lowercase variables in
`/etc/httpfin/httpfin.env` and restart `httpfin`.

To keep one troubleshooting run separate from ordinary traffic, add a
diagnostic session header to the requests:

```bash
curl -k -H 'X-Httpfin-Session: incident-17' \
  https://inspector.example.test:8443/api/catalog
```

The session ID is shown in the observation and makes the previous-request diff
compare only requests from the same session. It is a label, not a secret.

Before starting it, create `/run/httpfin` and grant the Nginx worker access to
the socket. Ready-to-use systemd unit and environment files are in
`deploy/systemd/`; the operating-modes guide covers the permission details.

In Nginx, point the module at the same Unix socket and enable it on the server
or location that proxies requests to your application:

```nginx
httpfin_socket /run/httpfin/events.sock;

server {
    listen 443 ssl;
    server_name api.example.test;

    ssl_certificate     /etc/nginx/tls/api.example.test.fullchain.pem;
    ssl_certificate_key /etc/nginx/tls/api.example.test.key;

    httpfin on;
    location / {
        proxy_pass http://your_application;
    }
}
```

For a local smoke test, create a self-signed certificate and map the example
hostname to localhost:

```bash
sudo install -d -m 0750 /etc/nginx/tls
sudo openssl req -x509 -nodes -newkey rsa:2048 -days 7 \
  -keyout /etc/nginx/tls/api.example.test.key \
  -out /etc/nginx/tls/api.example.test.fullchain.pem \
  -subj '/CN=api.example.test' \
  -addext 'subjectAltName=DNS:api.example.test'
echo '127.0.0.1 api.example.test' | sudo tee -a /etc/hosts
sudo nginx -t && sudo systemctl reload nginx
curl -kfsS https://api.example.test/health
```

The `-k` option is only for this local self-signed certificate. For a real
hostname, use a trusted certificate, for example with Certbot:

```bash
sudo certbot --nginx -d api.example.com
```

Certbot normally places the files under
`/etc/letsencrypt/live/api.example.com/`; point `ssl_certificate` and
`ssl_certificate_key` there, or copy/mount them to the paths above. Never use a
self-signed certificate in production.

See [`docs/OPERATING_MODES.md`](docs/OPERATING_MODES.md) for module
installation, socket permissions, and TLS configuration.

Now send a request through the application's entry point:

```bash
curl -fsS https://api.example.test/health \
  -H 'User-Agent: QA-client/1.0'
```

Verify that the request reached the collector and save reports:

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/api/ingest
curl -fsS http://127.0.0.1:8080/api/connections
curl -fsS http://127.0.0.1:8080/api/connections/<request-id>
curl -fsS http://127.0.0.1:8080/api/report > httpfin-report.txt
curl -fsS http://127.0.0.1:8080/report > httpfin-report.html
```

Open the status dashboard on port `8080` at <http://127.0.0.1:8080/>. The
standalone HTML snapshot is available at <http://127.0.0.1:8080/report>, the
aggregated snapshot at `/api/snapshot`, and live events at `/events` (SSE).
The dashboard shows recent observations, the detection point, transport
evidence, and details for the selected record.

In live mode, opening a row loads its complete observation with
`GET /api/connections/{request-id}`; the static HTML export remains
self-contained.

`GET /api/ingest` exposes the ingest pipeline counters. `received` is the
number of events read, `decoded` is valid JSON, `stored` reached the collector
store, and `dropped` was rejected as malformed or invalid. These counters
describe telemetry delivery.

For ingress-nginx, send its JSON `log-format-upstream` records to the same
endpoint. One POST may contain one JSON object or newline-delimited JSON:

```bash
printf '%s\n' '{"time":"2026-11-29T12:04:05Z","remote_addr":"203.0.113.8","request_id":"req-17","method":"GET","path":"/v1/orders","host":"api.example.com","status":200,"request_time":0.042,"upstream_response_time":0.038,"upstream_status":200,"upstream_addr":"10.42.1.17:8080","namespace":"payments","ingress_name":"api-ingress","service_name":"orders-api","user_agent":"curl/8.7.1"}' | curl -fsS http://127.0.0.1:8080/api/ingest --data-binary @-
```

The normalized observation keeps the client, ingress route, Kubernetes
service, upstream and request ID together. The endpoint accepts access-log
telemetry; it does not query the Kubernetes API.

By default the collector listens only on `127.0.0.1:8080` and keeps a bounded
number of recent observations in memory.
Synthetic demo records are enabled only with `httpfin_demo=1`.

### Direct local mode

To inspect HTTP/TLS fields without Nginx or a real application, run `httpfin`
as a standalone Go listener. This is a local diagnostic mode, not production
traffic proxying:

```bash
go run ./cmd/httpfin
curl -v http://127.0.0.1:8080/healthz
```

### Demo mock API and smoke scenarios

The Docker image includes a deterministic mock backend behind `/app/`. It is
useful for demos and ingress smoke tests because latency, status codes and
payload size are explicit query parameters rather than random failures:

```bash
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/catalog'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/slow?delay_ms=250'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/error?status=503'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  'https://inspector.example.test:8443/app/api/rate-limit'
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  -H 'X-Request-ID: demo-17' \
  'https://inspector.example.test:8443/app/api/echo'
```

Available training routes are `catalog`, `orders`, `slow`, `error`,
`rate-limit`, `large`, `redirect` and `echo`. Delay is limited to 5 seconds,
payload size to 1 MiB, and the echo endpoint deliberately excludes secrets
such as `Authorization` and `Cookie`. The same checks run in
`tests/container-smoke.sh`.

### Client lab: browser and API-client matrix

For a repeatable demo with real client traffic, enable the optional Compose
profile:

```bash
docker compose --profile client-lab up --build \
  --abort-on-container-exit --exit-code-from client-lab
```

The stand contains the built-in `httpfin-mock-api` behind the Nginx TLS
ingress. The client lab sends the same scenarios through `/app/` using real
Firefox, Chromium, branded Google Chrome, branded Microsoft Edge, emulated
Android Pixel, iPhone and iPad, curl over HTTP/2, and Newman with a Postman
collection. It writes the HTML matrix plus
PNG screenshots to `artifacts/httpfin-client-matrix.html`,
`artifacts/httpfin-wow-matrix.png`, and `artifacts/httpfin-wow-status.png`.

The image runs on Linux, so real Safari is intentionally not included: Safari
requires a macOS runner. The lab does include iPhone and iPad browser-context
emulation through Playwright WebKit, clearly labelled as emulation rather than
physical-device coverage.

The mock routes are deterministic: `catalog` and `echo` return 200,
`slow?delay_ms=180` adds latency, `error?status=503` returns 503, and
`rate-limit` returns 429. Each client uses a distinct `X-Request-ID`, so the
result can be followed from the client matrix to the httpfin observation.

## Main deployment

```text
client -- TLS --> Nginx -- HTTP --> API
                    │
                    └─ httpfin module → Go collector → report/API
```

In the recommended mode, Nginx terminates TLS and exposes the HTTP request,
negotiated TLS version, SNI, and ALPN to the module. The module sends one
bounded, non-blocking event to Go over a Unix datagram socket. If the collector
is unavailable, Nginx continues serving requests, but the event may be lost.

Reports are generated when `/api/report` is requested. The service does not
write a report file; save the response by redirecting command output.

## What the current httpfin provides

- HTTP method, target, status, and source address;
- User-Agent and a heuristic client profile;
- TLS version, SNI, and ALPN when available at the observation point;
- changes between sequential observations;
- a JSON API, UI, and text report.

In direct Go mode, timing and response size are stored in the observation. The
Nginx module also sends request time, response size, and server protocol when
those variables are available.

## Important limits

The available fields depend on the observation point. An empty field means
“not observed at this point”, not that the client is invalid.

### Nginx HTTP module

After TLS termination, the module sees Nginx request-level data: method, URI,
User-Agent, source address, final HTTP status, negotiated TLS version, SNI,
and ALPN. It also sends request time, response size, and server protocol. The
event goes to Go after request processing through a non-blocking Unix datagram.

Response headers are not part of the current event schema.

Timing and response size are normalized into `elapsed_ms` and `bytes` when the
Nginx variables are available; missing values remain zero.

### Direct Go TLS

When `httpfin` terminates HTTPS itself, it additionally records the negotiated
TLS version, SNI, selected ALPN, and the client's offered ALPN list. In this
mode httpfin also measures response time and size.

### TLS passthrough

With TLS passthrough, Nginx does not terminate TLS and only forwards the
encrypted stream. The httpfin HTTP module cannot see the URL, headers,
User-Agent, or response status in that path. `ssl_preread` can expose SNI,
offered ALPN, and the advertised TLS version to Nginx for routing, but the
current httpfin version does not ingest those stream fields as a full
observation.

User-Agent and the profile inferred from it are client-declared or heuristic
signals and can be spoofed. TLS fields describe what reached the selected
termination point; they do not prove client identity. Reports are for
diagnostics, not authentication or blocking.

## Docker

The Docker image is a **demo/smoke image**. It contains Nginx, httpfin, and a
small mock API. It is not a production backend and does not connect to your
business application.

Nginx accepts HTTPS on `8443`, sends events to Go over a Unix socket, and
proxies `/app/` requests to the built-in mock API at `127.0.0.1:9000`. The
httpfin status dashboard and API remain available on the other routes.

### The diagnostic polygon

The included Docker stand is a small, repeatable ingress test polygon. It puts
several real client types on one side of the same Nginx TLS edge and a
deterministic mock API on the other. The route, responses and request IDs stay
fixed while the client-visible signals change.

The main overview is the complete client matrix: the same success, latency,
`503` and `429` scenarios from CLI, Postman, desktop browsers, and Android,
iPhone, and iPad mobile emulation. It shows client mode, coverage, and the
outcome of every probe in one frame.

![Complete httpfin client matrix: 45/45 scenarios through the same ingress](artifacts/httpfin-wow-matrix.png)

The runnable matrix is also available as [HTML](artifacts/httpfin-client-matrix.html).
The companion status-page capture shows how the same traffic appears inside
httpfin: observed profiles, statuses, timing and TLS/HTTP details.

![httpfin status page observed at the ingress](artifacts/httpfin-wow-status.png)

The lab runs the same `/app/` scenarios in Firefox, Chromium, Google Chrome,
Microsoft Edge, emulated Android Pixel, emulated iPhone and emulated iPad via
Playwright WebKit, plus HTTP/2 `curl` and Newman with the Postman collection.
The mobile scenarios use browser-context emulation. They make User-Agent,
touch/mobile signals, Client Hints, and viewport differences reproducible; they
are not a physical Android or iPhone and do not prove a specific model.

This verifies TLS termination, the Nginx module, event delivery, an application
request, and reporting. Try it immediately after startup:

```bash
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/app/api/catalog
curl -k --resolve inspector.example.test:8443:127.0.0.1 -X POST \
  https://inspector.example.test:8443/app/login
```

To observe a real application, replace `proxy_pass` in the Nginx configuration
with the API upstream and keep a separate route to the collector for the status
dashboard and reports.

In the Docker smoke setup, Nginx exposes the status dashboard and API over
HTTPS on port `8443` at
<https://inspector.example.test:8443/>. The direct collector dashboard uses
port `8080` instead.

```bash
docker compose up --build
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/healthz
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/api/report > httpfin-report.txt
```

Without the Compose plugin:

```bash
docker build --pull=false -t httpfin:local .
docker run -d --rm --name httpfin -p 8443:8443 httpfin:local
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/healthz
curl -k --resolve inspector.example.test:8443:127.0.0.1 \
  https://inspector.example.test:8443/api/report > httpfin-report.txt
docker rm -f httpfin
```

The image creates a temporary self-signed certificate for testing only. In
production, provide the real certificate and key to Nginx as read-only secrets.
If Alpine cannot download packages because of DNS, retry the build with
`--network=host`.

## Documentation

- [`docs/USE_CASES.md`](docs/USE_CASES.md) — practical workflows for API, QA, and operations;
- [`docs/OPERATING_MODES.md`](docs/OPERATING_MODES.md) — TLS, certificates, and Nginx modes;
- [`docs/INTEGRATION_FORMAT.md`](docs/INTEGRATION_FORMAT.md) — module events and report format;
- [`docs/DEVOPS_RUNBOOK.md`](docs/DEVOPS_RUNBOOK.md) — operational troubleshooting;
- [`docs/OBSERVATION_SEMANTICS.md`](docs/OBSERVATION_SEMANTICS.md) — semantics of observed HTTP and transport evidence;
- [`docs/SECURITY_AUDIT.md`](docs/SECURITY_AUDIT.md) — security and reliability audit;
- [`TODO.md`](TODO.md) — current work plan.

## Development checks

```bash
go test ./...
go vet ./...
./tests/nginx-module-static.sh
./tests/container-smoke.sh
```

The full Docker/Nginx module build is available manually through the GitHub
Actions workflow `Manual Docker build`. Fast CI checks the Go code and module
source.

Russian documentation: [`README.ru.md`](README.ru.md).
