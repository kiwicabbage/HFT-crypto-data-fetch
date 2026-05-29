// Command collector streams Bybit orderbook data to Google Cloud Storage.
// One gzip-compressed NDJSON file is written per UTC hour, per symbol.
//
// Usage (single symbol):
//
//	GCS_BUCKET=crypto-hft-data GOOGLE_APPLICATION_CREDENTIALS=/path/to/key.json \
//	  ./collector --symbols BTCUSDT --depth 50
//
// Usage (multiple symbols):
//
//	./collector --symbols BTCUSDT,ETHUSDT,SOLUSDT --depth 50
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"cloud.google.com/go/storage"
	"google.golang.org/api/option"
	"hft-data-fetch/internal/bybit"
	"hft-data-fetch/internal/writer"
)

func main() {
	// ── CLI flags ─────────────────────────────────────────────────────────────
	bucket   := flag.String("bucket", envOr("GCS_BUCKET", ""), "GCS bucket name (or set GCS_BUCKET env var)")
	symbols  := flag.String("symbols", envOr("SYMBOLS", "BTCUSDT"), "Comma-separated list of symbols, e.g. BTCUSDT,ETHUSDT,SOLUSDT")
	depth    := flag.Int("depth", 50, "Orderbook depth (1/50/200/1000)")
	keyFile  := flag.String("key", envOr("GOOGLE_APPLICATION_CREDENTIALS", ""), "Path to GCS service-account key JSON")
	flag.Parse()

	if *bucket == "" {
		fmt.Fprintln(os.Stderr, "error: --bucket or GCS_BUCKET is required")
		flag.Usage()
		os.Exit(1)
	}

	// Parse and validate the symbol list.
	symbolList := parseSymbols(*symbols)
	if len(symbolList) == 0 {
		fmt.Fprintln(os.Stderr, "error: --symbols must contain at least one symbol")
		os.Exit(1)
	}

	log.Printf("=== HFT Data Collector ===")
	log.Printf("Exchange : Bybit (linear perpetual)")
	log.Printf("Symbols  : %v", symbolList)
	log.Printf("Depth    : %d", *depth)
	log.Printf("Bucket   : gs://%s", *bucket)

	// ── Context wired to Ctrl+C / SIGTERM ────────────────────────────────────
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// ── GCS client (shared across all symbols) ────────────────────────────────
	var opts []option.ClientOption
	if *keyFile != "" {
		log.Printf("Auth     : service-account key %s", *keyFile)
		opts = append(opts, option.WithCredentialsFile(*keyFile))
	} else {
		log.Println("Auth     : Application Default Credentials")
	}

	gcsClient, err := storage.NewClient(ctx, opts...)
	if err != nil {
		log.Fatalf("failed to create GCS client: %v", err)
	}
	defer gcsClient.Close()

	// ── Launch one feed+writer pair per symbol ────────────────────────────────
	// WaitGroup tracks all writer goroutines so we know when they have all
	// flushed their final data before the process exits.
	var wg sync.WaitGroup

	for _, sym := range symbolList {
		sym := sym // capture loop variable — important in Go < 1.22

		// Each symbol gets its own channel and its own GCS path.
		// e.g. bybit/linear/ETHUSDT/orderbook50
		msgCh     := make(chan bybit.RawMessage, 100_000)
		objPrefix := fmt.Sprintf("bybit/linear/%s/orderbook%d", sym, *depth)

		feed := bybit.New(sym, *depth)
		w    := writer.New(gcsClient, *bucket, objPrefix)

		// Feed goroutine: WebSocket → channel
		go feed.Run(ctx, msgCh)

		// Writer goroutine: channel → GCS
		// The WaitGroup ensures main() doesn't exit until this goroutine
		// has finished flushing its final partial-hour file.
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Run(ctx, msgCh)
		}()

		log.Printf("[main] started collector for %s (depth=%d, prefix=%s)", sym, *depth, objPrefix)
	}

	// ── Wait for shutdown signal ──────────────────────────────────────────────
	<-ctx.Done()
	log.Println("Shutdown signal received — waiting for all writers to finish…")

	// Block until every writer goroutine has returned (and flushed its data).
	wg.Wait()
	log.Println("Done.")
}

// parseSymbols splits a comma-separated symbol string, trims whitespace,
// and removes any empty entries.
// "BTCUSDT, ETHUSDT , SOLUSDT" → ["BTCUSDT", "ETHUSDT", "SOLUSDT"]
func parseSymbols(raw string) []string {
	parts := strings.Split(raw, ",")
	var out []string
	for _, p := range parts {
		s := strings.TrimSpace(strings.ToUpper(p))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// envOr returns the environment variable value or def if not set.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
