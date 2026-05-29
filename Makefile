.PHONY: build build-linux run clean deploy

BINARY      := collector
BINARY_LINUX:= collector-linux
CMD         := ./cmd/collector

# ── Local build (your Mac) ────────────────────────────────────────────────────
build:
	go build -o $(BINARY) $(CMD)

# ── Linux build for AWS EC2 (amd64) ──────────────────────────────────────────
build-linux:
	GOOS=linux GOARCH=amd64 go build -o $(BINARY_LINUX) $(CMD)

# ── Run locally (requires .env or exported env vars) ─────────────────────────
run: build
	@test -n "$$GCS_BUCKET" || (echo "ERROR: GCS_BUCKET not set" && exit 1)
	@test -n "$$GOOGLE_APPLICATION_CREDENTIALS" || (echo "ERROR: GOOGLE_APPLICATION_CREDENTIALS not set" && exit 1)
	./$(BINARY) --symbols BTCUSDT --depth 50

# ── Copy the Linux binary to your AWS VM ────────────────────────────────────
# Usage: make deploy VM=ubuntu@<your-ec2-ip> KEYPATH=~/.ssh/your-key.pem
deploy: build-linux
	@test -n "$(VM)"     || (echo "ERROR: VM not set. Usage: make deploy VM=ubuntu@1.2.3.4 KEYPATH=~/.ssh/key.pem" && exit 1)
	@test -n "$(KEYPATH)"|| (echo "ERROR: KEYPATH not set." && exit 1)
	scp -i $(KEYPATH) $(BINARY_LINUX) $(VM):~/$(BINARY)
	@echo "✓ Binary uploaded to $(VM):~/$(BINARY)"
	@echo "  Now SSH in and run: sudo systemctl restart hft-collector"

# ── Remove built binaries ────────────────────────────────────────────────────
clean:
	rm -f $(BINARY) $(BINARY_LINUX)
