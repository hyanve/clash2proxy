<div align="center">
  <img src="web/public/logo.png" alt="clash2proxy logo" width="84" height="84" style="border-radius: 18px;" />
  <h1>clash2proxy</h1>
  <p><strong>Turn Clash subscriptions into a high-performance dynamic proxy pool gateway for crawlers and programmatic workloads</strong></p>
  <p><a href="README.md">中文</a> · <strong>English</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/Core-Mihomo%20(Clash.Meta)-1677ff?style=flat-square" alt="Mihomo" />
    <img src="https://img.shields.io/badge/UI-React%2019%20%2B%20Ant%20Design%20v6-13c2c2?style=flat-square&logo=react&logoColor=white" alt="React + Ant Design v6" />
    <img src="https://img.shields.io/badge/Crypto-AES--256--GCM-52c41a?style=flat-square" alt="AES-256-GCM" />
    <img src="https://img.shields.io/badge/Deploy-Single%20Binary%20%2F%20Docker-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker" />
  </p>
</div>

---

## Overview

`clash2proxy` is a lightweight dynamic proxy pool gateway with an embedded **Mihomo (Clash.Meta)** protocol stack. Import Clash YAML subscription URLs, local YAML files, share URIs, or QR code images, and `clash2proxy` automatically parses nodes, checks health, identifies real exit IPs and countries, and exposes a unified proxy gateway supporting **multi-account authentication**, **per-region exit IP rotation**, **sticky sessions**, and **transparent dial failover** over HTTP / HTTPS CONNECT / SOCKS5 (with optional inbound TLS).

```mermaid
flowchart LR
    Client["Crawler / Programmatic Client"] --> Listener["Mixed Listener (HTTP / HTTPS / SOCKS5 / TLS)"]
    Listener --> Auth["Account Auth, IP Whitelist, Concurrency & Quota"]
    Auth --> Guard["Built-in SSRF Protection & REJECT Blacklist"]
    Guard --> Dispatcher["Dynamic Dispatcher (Exit-IP Dedup / Sticky / Strict Region)"]
    Dispatcher --> Retry["Transparent Dial Retry & Passive Circuit Breaker"]
    Retry --> Mihomo["Embedded Mihomo Outbound Stack"]
    Mihomo --> Target["Target Site"]
    Probe["CF Trace Probe (Health / Latency / Exit IP / Country)"] -.-> Dispatcher
```

---

## Screenshots

### Dashboard (Traffic Radar, Real-Time Throughput, Core Memory & 24h Traffic)
![Dashboard](docs/screenshots/dashboard.png)

### Nodes List (Multi-Filters, Batch URL Test & Cloudflare Shield Detection)
![Nodes](docs/screenshots/nodes.png)

### Proxy Accounts & URL Generator (Dark Mode)
![Accounts Dark Mode](docs/screenshots/accounts-dark.png)

### First-Run Setup Wizard
![Setup Wizard](docs/screenshots/setup.png)

---

## Key Features

- **Embedded Mihomo Core, Single Zero-Dependency Binary**: Natively supports Shadowsocks, VMess, VLESS, Trojan, Hysteria2, TUIC, HTTP, and SOCKS5 outbounds. The React frontend is embedded directly into a single static Go binary via `go:embed`.
- **Multi-Source Subscription & Node Import**:
  - Supports Clash YAML subscription URLs (automatically sends `User-Agent: clash.meta`, reads `Subscription-Userinfo` quota & expiry, and performs scheduled incremental diff syncs), local YAML uploads, Base64/URI pasting, and **QR code image upload / drag-and-drop / clipboard paste decoding**.
  - Subscription fetching supports **Direct / Via Healthy Pool Nodes / Custom Upstream Proxy** modes so subscriptions blocked in your local network still sync smoothly.
  - Built-in fake-node exclude regex (filters out info/expiry notice entries), plus per-subscription include/exclude regex and per-node toggles.
- **Commercial-Grade Dynamic Username Routing (URL-Safe Across All Languages)**:
  - **Rotating IP**: Deduplicates by **real exit IP** before round-robin selection so relay nodes sharing one landing IP do not cause pseudo-rotation.
  - **Sticky Session IP**: Pins a session ID to the same exit node for a configurable TTL in minutes; supports `-strict` mode to prevent silent IP drift on failure.
  - **Strict Region Isolation**: Returns an error immediately if no healthy node exists in the requested region—never silently falls back to another country.
- **Health Probes, Target URL Testing & Cloudflare Shield Detection**:
  - Background probes hit `cp.cloudflare.com/cdn-cgi/trace` (with `generate_204` fallback) to verify liveness, measure latency, and detect real exit IPs and ISO country codes in a single request.
  - Supports **single-node and batch target URL testing** (customizable `User-Agent`) with automatic detection of `cf-mitigated`, Turnstile, JS Challenge, `Just a moment...`, and Cloudflare WAF blocks. Custom node pools can also auto-exclude CF-shielded nodes.
- **Traffic Radar & Real-Time Runtime Telemetry**:
  - Lightweight, 100% offline pixel **Traffic Radar** supporting instant **3D Globe / 2D Map** switching to visualize live request paths from your local origin through exit nodes to destination countries, alongside Top Target Countries, Request Routes, and Active Connections views. Supports optional local `GeoLite2-Country.mmdb` files for offline IP lookups.
  - Second-level **real-time upload/download throughput** & **60s speed chart**, **core heap memory stats** (InUse / Alloc / Sys / GC), goroutine count, loaded Mihomo adapters, and uptime with minimal CPU/RAM overhead.
- **Security & At-Rest Encryption**:
  - Subscription URLs, custom fetch proxies, raw node JSON configs, proxy account passwords, and TLS private keys are all encrypted at rest with **AES-256-GCM**, backed by an independent master key via environment variable or a `0600` key file.
  - Ships with 9 immutable private/loopback/cloud-metadata CIDR rules to prevent SSRF, plus custom domain suffix, wildcard, and IP/CIDR blacklists with batch import.
  - Generates strong random account credentials and enforces source IP whitelists, total traffic quotas, and max concurrency limits.
- **Modern Floating-Capsule Web Console (React 19 + Ant Design v6)**: Floating capsule icon rail (expandable to a labeled sidebar) and floating top bar, **English / Chinese i18n**, **Light / Dark theme**, ISO country flags, live access logs, and pluggable `Repository` (SQLite -> PostgreSQL) / `StateStore` (Memory -> Redis) interfaces.

---

## Quick Start

### Option 1: Docker Compose (Recommended — Prebuilt GHCR Images)

Prebuilt multi-arch images (`linux/amd64` and `linux/arm64`) require no local compilation:

```bash
# 1. Prepare environment file
cp .env.example .env
# Optional: generate CLASH2PROXY_MASTER_KEY and CLASH2PROXY_JWT_SECRET with `openssl rand -hex 32`

# 2. Pull the latest image and start in background
docker compose pull && docker compose up -d
```

Open `http://<host-ip>:9090` to complete the initial setup wizard. The default mixed proxy port is `:10800`.

### Option 2: Local Docker Build or Single-Binary Source Build

```bash
# Build local Docker image and launch with docker compose
docker build -t clash2proxy:latest .
CLASH2PROXY_IMAGE=clash2proxy:latest docker compose up -d

# Or build a standalone single binary (requires Go 1.25+ and Node.js 22+)
cd web && npm install && cd ..
make build
./bin/clash2proxy
```

---

## Dynamic Proxy Routing Syntax

A single mixed listener port serves **HTTP, HTTPS (CONNECT), and SOCKS5** simultaneously. Control routing directly through username parameters without changing client code:

| Mode | Username Format | Description |
| :--- | :--- | :--- |
| Global Rotating IP | `<user>` | Rotates across all healthy nodes available to the account, deduplicated by real exit IP |
| Region Rotating IP | `<user>-region-<CODE>` | Rotates only among healthy nodes in the specified ISO country/region (e.g. `US`, `HK`, `JP`) |
| Sticky Session IP | `<user>-region-<CODE>-sid-<ID>-t-<MIN>` | Pins session `<ID>` to one exit node for `<MIN>` minutes |
| Strict Sticky Mode | `<user>-region-<CODE>-sid-<ID>-t-<MIN>-strict` | Fails immediately if the pinned node becomes unavailable instead of drifting to another node |

### Examples

```bash
# 1. Dynamic rotating US nodes (HTTP/HTTPS)
curl -x "http://u_demo01:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace
curl -x "http://u_demo01-region-US:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace

# 2. Sticky JP session for 10 minutes (SOCKS5)
curl -x "socks5h://u_demo01-region-JP-sid-job01-t-10:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace
```

```python
import requests

proxies = {
    "http": "http://u_demo01-region-US-sid-task42-t-15:YourPass@127.0.0.1:10800",
    "https": "http://u_demo01-region-US-sid-task42-t-15:YourPass@127.0.0.1:10800",
}
print(requests.get("https://cp.cloudflare.com/cdn-cgi/trace", proxies=proxies, timeout=10).text)
```

---

## Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `CLASH2PROXY_DATA_DIR` | `./data` | Directory for the SQLite database, optional GeoIP `.mmdb`, and default key files |
| `CLASH2PROXY_ADMIN_ADDR` | `:9090` | Listen address for the Web UI and REST API |
| `CLASH2PROXY_MASTER_KEY` | Auto-generated | AES-256-GCM master key for encrypting sensitive DB fields (recommended via env in production) |
| `CLASH2PROXY_JWT_SECRET` | Auto-generated | JWT signing secret for admin console sessions |

---

## Development & Testing

```bash
# Run all Go backend unit tests (encryption, dispatcher, auth, CF detection, GeoIP, API)
make test

# Build frontend only / Build Go single binary only
make build-web
make build-go
```
