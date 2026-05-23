// Package bybit streams the Bybit linear-perpetual orderbook via WebSocket.
// It buffers every raw message (snapshot + delta) with a nanosecond receive
// timestamp and forwards them to the caller's channel for persistent storage.
package bybit

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsURL        = "wss://stream.bybit.com/v5/public/linear"
	pingInterval = 20 * time.Second
)

// RawMessage is one orderbook event as received from Bybit, wrapped with the
// wall-clock nanosecond timestamp at which we received it.
type RawMessage struct {
	RecvNs int64           `json:"recv_ns"` // time.Now().UnixNano() on receipt
	Raw    json.RawMessage `json:"raw"`     // verbatim bytes from the WebSocket
}

// Feed connects to Bybit and emits RawMessages.
type Feed struct {
	Symbol string // e.g. "BTCUSDT"
	Depth  int    // e.g. 50
}

// New creates a Feed for the given symbol and orderbook depth.
func New(symbol string, depth int) *Feed {
	return &Feed{Symbol: symbol, Depth: depth}
}

// topic returns the WS subscription string, e.g. "orderbook.50.BTCUSDT".
func (f *Feed) topic() string {
	return fmt.Sprintf("orderbook.%d.%s", f.Depth, f.Symbol)
}

// Run starts the feed loop. It reconnects automatically on any error.
// Messages are sent to out; if out is full the message is dropped (never blocks).
// Run returns when ctx is cancelled.
func (f *Feed) Run(ctx context.Context, out chan<- RawMessage) {
	backoff := 3 * time.Second
	for {
		if err := f.connect(ctx, out); err != nil {
			log.Printf("[bybit] disconnected (%v) — reconnecting in %s", err, backoff)
		} else {
			log.Println("[bybit] connection closed cleanly")
		}

		select {
		case <-ctx.Done():
			log.Println("[bybit] context cancelled — stopping")
			return
		case <-time.After(backoff):
			// cap backoff at 30s
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
		}
	}
}

// connect opens one WebSocket session and runs until an error or ctx cancel.
func (f *Feed) connect(ctx context.Context, out chan<- RawMessage) error {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close()

	log.Printf("[bybit] connected — subscribing to %s", f.topic())

	// Subscribe to the orderbook topic.
	sub := map[string]any{
		"op":   "subscribe",
		"args": []string{f.topic()},
	}
	if err := conn.WriteJSON(sub); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}

	// Heartbeat goroutine — Bybit drops the connection without a ping every 20s.
	go func() {
		t := time.NewTicker(pingInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := conn.WriteMessage(
					websocket.TextMessage, []byte(`{"op":"ping"}`),
				); err != nil {
					return
				}
			}
		}
	}()

	for {
		// Honour context cancellation between reads.
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}

		recvNs := time.Now().UnixNano()

		// Wrap the raw bytes; the caller stores the full payload as-is.
		msg := RawMessage{
			RecvNs: recvNs,
			Raw:    json.RawMessage(raw),
		}

		select {
		case out <- msg:
		default:
			log.Println("[bybit] channel full — message dropped")
		}
	}
}
