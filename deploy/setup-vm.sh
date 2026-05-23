#!/usr/bin/env bash
# deploy/setup-vm.sh
# Run this script ONCE on a fresh AWS EC2 Ubuntu instance.
# It installs Go, copies the service file, and enables the systemd service.
#
# Usage (from your Mac):
#   scp -i ~/.ssh/your-key.pem deploy/setup-vm.sh ubuntu@<EC2-IP>:~/
#   ssh -i ~/.ssh/your-key.pem ubuntu@<EC2-IP> 'bash setup-vm.sh'

set -euo pipefail

echo "=== HFT Collector — VM Setup Script ==="

# ── 1. Install Go (if not already installed) ──────────────────────────────────
GO_VERSION="1.22.5"
if ! command -v go &>/dev/null; then
  echo "[1/5] Installing Go $GO_VERSION..."
  curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" -o /tmp/go.tar.gz
  sudo tar -C /usr/local -xzf /tmp/go.tar.gz
  echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
  export PATH=$PATH:/usr/local/go/bin
  echo "      Go $(go version) installed"
else
  echo "[1/5] Go already installed: $(go version)"
fi

# ── 2. Create directory for binary ───────────────────────────────────────────
echo "[2/5] Ensuring ~/collector directory exists..."
mkdir -p ~/bin

# ── 3. Install the systemd service file ──────────────────────────────────────
echo "[3/5] Installing systemd service..."
if [ -f ~/hft-collector.service ]; then
  sudo cp ~/hft-collector.service /etc/systemd/system/hft-collector.service
  sudo systemctl daemon-reload
  sudo systemctl enable hft-collector
  echo "      Service installed and enabled"
else
  echo "      WARNING: hft-collector.service not found — copy it first."
  echo "      scp -i key.pem deploy/hft-collector.service ubuntu@<IP>:~/"
fi

# ── 4. Remind user to upload the key file ────────────────────────────────────
echo ""
echo "[4/5] IMPORTANT — Upload your GCS key file:"
echo "      From your Mac, run:"
echo "      scp -i ~/.ssh/your-key.pem ~/hft-collector-key.json ubuntu@<EC2-IP>:~/"
echo "      chmod 600 ~/hft-collector-key.json"

# ── 5. Remind user to upload the binary ──────────────────────────────────────
echo ""
echo "[5/5] IMPORTANT — Upload the Linux binary:"
echo "      From your Mac, run:"
echo "      make build-linux"
echo "      scp -i ~/.ssh/your-key.pem collector-linux ubuntu@<EC2-IP>:~/collector"
echo "      ssh ubuntu@<EC2-IP> 'chmod +x ~/collector'"

echo ""
echo "=== Once binary and key are uploaded, start the service: ==="
echo "      sudo systemctl start hft-collector"
echo "      sudo systemctl status hft-collector"
echo "      journalctl -u hft-collector -f   # tail live logs"
