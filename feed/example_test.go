package feed_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/alibaqbani/tradewind/feed"
	"github.com/gorilla/websocket"
)

// ExampleClient connects to a local Binance-shaped server, subscribes
// to one trade stream, and reads one trade event. The real client
// connects to wss://stream.binance.com:9443/stream; the server here
// stands in for it so the example runs without network.
func ExampleClient() {
	// Minimal Binance-shaped server: it answers SUBSCRIBE, then sends
	// one trade event in the combined-stream envelope.
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var req map[string]any
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"result": nil, "id": req["id"]})
		_ = conn.WriteMessage(websocket.TextMessage,
			[]byte(`{"stream":"btcusdt@trade","data":`+tradeJSON+`}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := feed.NewClient(feed.Config{URL: "ws://" + strings.TrimPrefix(srv.URL, "http://")})
	if err := client.Connect(ctx); err != nil {
		panic(err)
	}
	defer func() { _ = client.Close() }()

	if err := client.SubscribeTrade(ctx, "BTCUSDT"); err != nil {
		panic(err)
	}

	select {
	case ev := <-client.Events():
		fmt.Printf("trade %s %.2f x %.4f (%s)\n",
			ev.Trade.Symbol, ev.Trade.Price, ev.Trade.Quantity, ev.Trade.Side)
	case <-ctx.Done():
		panic("timed out waiting for trade event")
	}
	// Output: trade BTCUSDT 50000.00 x 0.0100 (BUY)
}
