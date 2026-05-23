// Package writer buffers incoming messages and flushes one gzip-compressed
// NDJSON file per UTC hour to Google Cloud Storage.
//
// Object naming: <prefix>/<YYMMDDH2H2>.ndjson.gz
// where YYMMDDH2H2 is the two-digit year, month, day, and two-digit UTC hour.
// Example: bybit/linear/BTCUSDT/orderbook50/26052215.ndjson.gz
package writer

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"time"

	"cloud.google.com/go/storage"
	"hft-data-fetch/internal/bybit"
)

// GCSWriter writes hourly gzip NDJSON files to GCS.
type GCSWriter struct {
	client    *storage.Client
	bucket    string
	objPrefix string // e.g. "bybit/linear/BTCUSDT/orderbook50"

	currentHour time.Time    // UTC hour currently being buffered (truncated to hour)
	buf         []bybit.RawMessage
}

// New creates a GCSWriter.
//   - client:    an authenticated *storage.Client
//   - bucket:    GCS bucket name (e.g. "crypto-hft-data")
//   - objPrefix: path prefix inside the bucket (e.g. "bybit/linear/BTCUSDT/orderbook50")
func New(client *storage.Client, bucket, objPrefix string) *GCSWriter {
	return &GCSWriter{
		client:    client,
		bucket:    bucket,
		objPrefix: objPrefix,
	}
}

// Run reads from in, batches by UTC hour, and flushes each completed hour to GCS.
// It also flushes any pending data when ctx is cancelled.
func (w *GCSWriter) Run(ctx context.Context, in <-chan bybit.RawMessage) {
	for {
		select {
		case msg, ok := <-in:
			if !ok {
				// channel closed — flush whatever is left
				w.flushIfNeeded(ctx, time.Time{})
				return
			}
			msgHour := time.Unix(0, msg.RecvNs).UTC().Truncate(time.Hour)

			// First message ever: initialise the current hour.
			if w.currentHour.IsZero() {
				w.currentHour = msgHour
			}

			// Hour has rolled over → flush the previous buffer.
			if msgHour.After(w.currentHour) {
				if err := w.flush(ctx, w.currentHour); err != nil {
					log.Printf("[writer] flush failed: %v", err)
				}
				w.currentHour = msgHour
				w.buf = w.buf[:0] // reset buffer
			}

			w.buf = append(w.buf, msg)

		case <-ctx.Done():
			// Shutdown: flush whatever is still buffered.
			if len(w.buf) > 0 {
				log.Println("[writer] context cancelled — flushing partial hour buffer")
				if err := w.flush(context.Background(), w.currentHour); err != nil {
					log.Printf("[writer] final flush failed: %v", err)
				}
			}
			return
		}
	}
}

// flushIfNeeded flushes the buffer if it is non-empty and before targetHour.
// Pass time.Time{} to force-flush regardless of hour.
func (w *GCSWriter) flushIfNeeded(ctx context.Context, targetHour time.Time) {
	if len(w.buf) == 0 {
		return
	}
	if targetHour.IsZero() || w.currentHour.Before(targetHour) {
		if err := w.flush(ctx, w.currentHour); err != nil {
			log.Printf("[writer] flush failed: %v", err)
		}
		w.buf = w.buf[:0]
	}
}

// objName returns the GCS object name for the given UTC hour.
// Format: <prefix>/YYMMDDH2H2.ndjson.gz  e.g. .../26052215.ndjson.gz
func (w *GCSWriter) objName(hour time.Time) string {
	// Go time format: "060102" = YYMMDD, then two-digit hour.
	name := fmt.Sprintf("%s%s%02d.ndjson.gz",
		w.objPrefix+"/",
		hour.Format("060102"),
		hour.Hour(),
	)
	return name
}

// flush writes all buffered messages for the given hour to GCS as gzip NDJSON.
func (w *GCSWriter) flush(ctx context.Context, hour time.Time) error {
	if len(w.buf) == 0 {
		return nil
	}

	objName := w.objName(hour)
	log.Printf("[writer] flushing %d messages → gs://%s/%s",
		len(w.buf), w.bucket, objName)

	obj := w.client.Bucket(w.bucket).Object(objName)
	wc := obj.NewWriter(ctx)
	wc.ContentType = "application/gzip"

	// Wrap the GCS object writer with gzip.
	gz := gzip.NewWriter(wc)

	enc := json.NewEncoder(gz)
	for i := range w.buf {
		if err := enc.Encode(w.buf[i]); err != nil {
			// Best effort: close writers and return error.
			gz.Close()  //nolint:errcheck
			wc.Close()  //nolint:errcheck
			return fmt.Errorf("encode message %d: %w", i, err)
		}
	}

	if err := gz.Close(); err != nil {
		wc.Close() //nolint:errcheck
		return fmt.Errorf("close gzip: %w", err)
	}

	// Closing the GCS writer commits the object.
	if err := wc.Close(); err != nil {
		return fmt.Errorf("close GCS writer: %w", err)
	}

	// Report size.
	attrs, err := obj.Attrs(ctx)
	if err == nil {
		log.Printf("[writer] ✓ %s — %.1f KB", objName, float64(attrs.Size)/1024)
	} else {
		log.Printf("[writer] ✓ %s — (size unknown: %v)", objName, err)
	}

	return nil
}

// DrainAndClose is a helper that closes the writer's underlying GCS resources.
// It satisfies the io.Closer interface for clean shutdown.
func DrainAndClose(w io.Closer) {
	if err := w.Close(); err != nil {
		log.Printf("[writer] close error: %v", err)
	}
}
