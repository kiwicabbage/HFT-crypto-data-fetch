# HFT Orderbook Data Collector

Streams Bybit perpetual orderbook data via WebSocket and saves **one gzip-compressed NDJSON file per UTC hour** to Google Cloud Storage.

> **Phase 1 scope:** BTC perpetual (`BTCUSDT`) on Bybit, orderbook depth 50.  
> Planned next: ETH, SOL; spot + perpetual; multi-exchange.

---

## Architecture

```
Bybit WebSocket
 orderbook.50.BTCUSDT  (20 ms updates)
        │
        ▼
 channel (100k buffer)
        │
        ▼
 GCS Writer — hourly flush
        │
        ▼
 gs://crypto-hft-data/
   bybit/linear/BTCUSDT/orderbook50/
     26052200.ndjson.gz   ← 2026-05-22 00:00–00:59 UTC
     26052201.ndjson.gz   ← 2026-05-22 01:00–01:59 UTC
     ...
     26052223.ndjson.gz   ← 2026-05-22 23:00–23:59 UTC
```

Each line in a file is one raw WebSocket event wrapped with a nanosecond receive timestamp:

```json
{"recv_ns":1716390601234567890,"raw":{"topic":"orderbook.50.BTCUSDT","type":"snapshot","ts":1716390601200,"data":{"s":"BTCUSDT","b":[["104500.00","1.234"]],"a":[["104501.00","0.567"]],"u":1234567,"seq":9876543},"cts":1716390601199}}
{"recv_ns":1716390601254321098,"raw":{"topic":"orderbook.50.BTCUSDT","type":"delta",...}}
```

---

## File Naming Convention

| UTC Hour | GCS Object |
|---|---|
| 00:00–00:59 | `…/26052200.ndjson.gz` |
| 15:00–15:59 | `…/26052215.ndjson.gz` |
| 23:00–23:59 | `…/26052223.ndjson.gz` |

Format: `YYMMDD` + two-digit UTC hour (`00`–`23`).

---

## Prerequisites

| Tool | Purpose |
|---|---|
| Go ≥ 1.22 | Build the binary |
| Google Cloud account | Storage target |
| GCS service-account key (JSON) | Authentication — **never commit this file** |

---

## Quick Start (Local / Mac)

### 1. Clone & build

```bash
git clone https://github.com/YOUR_USERNAME/26HFTdataFetch.git
cd 26HFTdataFetch
go build -o collector ./cmd/collector
```

### 2. Set up environment

```bash
cp .env.example .env
# Edit .env — fill in GCS_BUCKET and GOOGLE_APPLICATION_CREDENTIALS
```

### 3. Run

```bash
source .env
./collector --symbol BTCUSDT --depth 50
```

Or in one line:

```bash
GOOGLE_APPLICATION_CREDENTIALS=~/hft-collector-key.json \
GCS_BUCKET=crypto-hft-data \
./collector --symbol BTCUSDT --depth 50
```

**Expected output:**
```
=== HFT Data Collector ===
Exchange : Bybit (linear perpetual)
Symbol   : BTCUSDT
Depth    : 50
Bucket   : gs://crypto-hft-data
[bybit] connected — subscribing to orderbook.50.BTCUSDT
```

Every hour on the hour:
```
[writer] flushing 180342 messages → gs://crypto-hft-data/bybit/linear/BTCUSDT/orderbook50/26052215.ndjson.gz
[writer] ✓ bybit/linear/BTCUSDT/orderbook50/26052215.ndjson.gz — 18432.7 KB
```

Press `Ctrl+C` to stop — the current partial-hour buffer flushes to GCS before exit.

---

## CLI Flags

| Flag | Env Var | Default | Description |
|---|---|---|---|
| `--bucket` | `GCS_BUCKET` | *(required)* | GCS bucket name |
| `--key` | `GOOGLE_APPLICATION_CREDENTIALS` | *(optional)* | Path to service-account key JSON |
| `--symbol` | — | `BTCUSDT` | Trading symbol |
| `--depth` | — | `50` | Orderbook depth (1/50/200/1000) |

---

## Deploying on AWS EC2

### Step 1 — Launch an EC2 instance

- **AMI:** Ubuntu 22.04 LTS
- **Type:** `t3.micro` or larger
- **Security Group:** allow outbound HTTPS (443) for GCS uploads and WSS (443) for Bybit

### Step 2 — Cross-compile a Linux binary on your Mac

```bash
make build-linux
# produces: collector-linux
```

### Step 3 — Upload binary and GCS key to the VM

```bash
# Replace with your key path and EC2 IP
EC2_IP=1.2.3.4
SSH_KEY=~/.ssh/your-key.pem

# Upload binary
scp -i $SSH_KEY collector-linux ubuntu@$EC2_IP:~/collector
ssh -i $SSH_KEY ubuntu@$EC2_IP 'chmod +x ~/collector'

# Upload GCS service-account key (keep this secure)
scp -i $SSH_KEY ~/hft-collector-key.json ubuntu@$EC2_IP:~/
ssh -i $SSH_KEY ubuntu@$EC2_IP 'chmod 600 ~/hft-collector-key.json'

# Upload the systemd service file
scp -i $SSH_KEY deploy/hft-collector.service ubuntu@$EC2_IP:~/
```

Or use the Makefile shortcut for the binary:
```bash
make deploy VM=ubuntu@1.2.3.4 KEYPATH=~/.ssh/your-key.pem
```

### Step 4 — Install the systemd service on the VM

```bash
ssh -i $SSH_KEY ubuntu@$EC2_IP
```

Once inside the VM:

```bash
# Install service
sudo cp ~/hft-collector.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable hft-collector   # auto-start on reboot
sudo systemctl start hft-collector

# Check status
sudo systemctl status hft-collector

# Tail live logs
journalctl -u hft-collector -f
```

### Step 5 — Verify data in GCS

```bash
# Install gcloud on your Mac if not already
brew install --cask google-cloud-sdk

# List files
gcloud storage ls gs://crypto-hft-data/bybit/linear/BTCUSDT/orderbook50/

# Inspect a file
gcloud storage cp \
  gs://crypto-hft-data/bybit/linear/BTCUSDT/orderbook50/26052215.ndjson.gz \
  /tmp/test.ndjson.gz
zcat /tmp/test.ndjson.gz | head -5
```

---

## Makefile Targets

```bash
make build        # Build Mac binary
make build-linux  # Cross-compile Linux/amd64 binary for AWS
make run          # Build and run locally (requires .env)
make clean        # Remove compiled binaries

# Deploy binary to EC2 via scp:
make deploy VM=ubuntu@1.2.3.4 KEYPATH=~/.ssh/your-key.pem
```

---

## Project Structure

```
26HFTdataFetch/
├── cmd/
│   └── collector/
│       └── main.go              ← entrypoint, CLI flags, wires components
├── internal/
│   ├── bybit/
│   │   └── orderbook.go         ← WebSocket client, auto-reconnect
│   └── writer/
│       └── gcs.go               ← hourly GCS writer, gzip NDJSON
├── deploy/
│   ├── hft-collector.service    ← systemd unit file for AWS VM
│   └── setup-vm.sh              ← one-shot VM bootstrap script
├── .env.example                 ← template for environment variables
├── Makefile                     ← build, run, deploy shortcuts
├── go.mod
└── go.sum
```

---

## Security Notes

- **Never commit your GCS key JSON file.** It is blocked by `.gitignore`.
- The service account is granted `roles/storage.objectCreator` only — it can upload but cannot read or delete.
- On the VM, the key file is stored with `chmod 600` (owner read-only).

---

## Roadmap

- [ ] Add ETH, SOL perpetual feeds
- [ ] Add spot market feeds
- [ ] Add configurable symbol list via config file / env
- [ ] Prometheus metrics endpoint (messages/s, upload latency)
- [ ] Docker image for easier deployment
