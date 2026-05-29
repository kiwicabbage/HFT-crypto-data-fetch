# HFT Orderbook Data Collector

Streams Bybit linear-perpetual orderbook data via WebSocket and archives it as hourly gzip-compressed NDJSON files on Google Cloud Storage.

## Architecture

```
Bybit WebSocket ──► Feed (goroutine) ──► channel ──► Writer (goroutine) ──► GCS hourly file
```

One **feed + writer** goroutine pair runs per symbol. All symbols share a single GCS client.

**Output path pattern:**
```
gs://<bucket>/bybit/linear/<SYMBOL>/orderbook<DEPTH>/<YYMMDDH2H2>.ndjson.gz
```

Example: `gs://crypto-hft-data/bybit/linear/BTCUSDT/orderbook50/26052215.ndjson.gz`

---

## Quick Start

### 1. Prerequisites

- Go 1.22+
- A Google Cloud Storage bucket
- A GCS service-account key JSON (with `Storage Object Creator` role)

### 2. Configure

```bash
cp .env.example .env
# Edit .env and fill in GCS_BUCKET, SYMBOLS, GOOGLE_APPLICATION_CREDENTIALS
```

### 3. Build & Run (local)

```bash
# Source your env vars
export $(grep -v '^#' .env | xargs)

# Build and run
make run
```

### 4. Build for Linux / Deploy to AWS EC2

```bash
# Cross-compile for Linux (from Mac)
make build-linux

# Upload to EC2
make deploy VM=ubuntu@<EC2-IP> KEYPATH=~/.ssh/your-key.pem

# SSH in and restart the service
ssh -i ~/.ssh/your-key.pem ubuntu@<EC2-IP>
sudo systemctl restart hft-collector
```

---

## CLI Flags

| Flag | Default | Description |
|---|---|---|
| `--symbols` | `BTCUSDT` | Comma-separated list of symbols, e.g. `BTCUSDT,ETHUSDT,SOLUSDT` |
| `--depth` | `50` | Orderbook depth (`1` / `50` / `200` / `1000`) |
| `--bucket` | `$GCS_BUCKET` | GCS bucket name |
| `--key` | `$GOOGLE_APPLICATION_CREDENTIALS` | Path to service-account JSON key |

All flags can also be set via environment variables (see `.env.example`).

---

## Makefile Targets

| Command | Description |
|---|---|
| `make build` | Compile for your local OS |
| `make build-linux` | Cross-compile for Linux amd64 (for AWS EC2) |
| `make run` | Build and run locally (requires `.env` to be sourced) |
| `make deploy VM=... KEYPATH=...` | Build for Linux and upload to EC2 via scp |
| `make clean` | Remove compiled binaries |

---

## EC2 Deployment (systemd)

The `deploy/` directory contains:

- **`hft-collector.service`** — systemd unit file. Edit `ExecStart` to set your symbols.
- **`setup-vm.sh`** — one-time setup script for a fresh Ubuntu EC2 instance.

### First-time setup

```bash
# From your Mac — copy files to EC2
scp -i ~/.ssh/key.pem deploy/hft-collector.service ubuntu@<EC2-IP>:~/
scp -i ~/.ssh/key.pem hft-collector-key.json ubuntu@<EC2-IP>:~/
scp -i ~/.ssh/key.pem collector-linux ubuntu@<EC2-IP>:~/collector

# SSH in and install the service
ssh -i ~/.ssh/key.pem ubuntu@<EC2-IP>
chmod +x ~/collector
chmod 600 ~/hft-collector-key.json
sudo cp ~/hft-collector.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now hft-collector
```

### Useful commands on EC2

```bash
sudo systemctl status hft-collector       # check status
journalctl -u hft-collector -f            # tail live logs
sudo systemctl restart hft-collector      # restart after update
```

---

## File Layout

```
.
├── cmd/
│   └── collector/
│       └── main.go            # Entry point — parses flags, wires goroutines
├── internal/
│   ├── bybit/
│   │   └── orderbook.go       # WebSocket feed with auto-reconnect & heartbeat
│   └── writer/
│       └── gcs.go             # Hourly gzip NDJSON writer to GCS
├── deploy/
│   ├── hft-collector.service  # systemd unit file
│   └── setup-vm.sh            # One-time EC2 setup script
├── .env.example               # Copy to .env and fill in secrets
├── Makefile
├── go.mod
└── go.sum
```

---

## Data Format

Each line in the `.ndjson.gz` file is a JSON object:

```json
{"recv_ns": 1716394815123456789, "raw": {"topic":"orderbook.50.BTCUSDT","ts":1716394815120,...}}
```

| Field | Description |
|---|---|
| `recv_ns` | Nanosecond wall-clock timestamp when the message was received |
| `raw` | Verbatim JSON payload from Bybit — snapshot (`type:"snapshot"`) or delta (`type:"delta"`) |
