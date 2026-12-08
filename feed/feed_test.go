package feed_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/alibaqbani/tradewind/feed"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tradeJSON is one Binance trade event, as the server sends it.
const tradeJSON = `{"e":"trade","E":1672515782136,"s":"BTCUSDT","t":12345,"p":"50000.00","q":"0.0100","T":1672515782136,"m":false,"M":true}`

// depthJSON is one Binance partial-book depth snapshot.
const depthJSON = `{"lastUpdateId":160,"bids":[["49990.00","1.5"],["49980.00","2.0"]],"asks":[["50010.00","1.0"],["50020.00","3.0"]]}`

// testServer is a local Binance-shaped WebSocket server: it answers
// SUBSCRIBE and UNSUBSCRIBE like Binance and sends one trade event
// and one depth event per subscribed stream, in the combined-stream
// envelope. Tests drive it through its fields.
type testServer struct {
	t   *testing.T
	srv *httptest.Server

	mu           sync.Mutex
	conns        int
	subscribes   []string
	unsubscribes []string
	sent         int
	// burst is how many trade events to send per subscribed trade
	// stream. Default 1.
	burst int
	// closeFirst closes the first connection after its first event
	// batch, so the client must reconnect.
	closeFirst bool
	// reject, when set, decides whether a stream name is rejected
	// with a server error instead of subscribed.
	reject func(stream string) bool
	pong   atomic.Bool
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	s := &testServer{t: t, burst: 1}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		s.mu.Lock()
		s.conns++
		connNo := s.conns
		s.mu.Unlock()

		conn.SetPongHandler(func(string) error {
			s.pong.Store(true)
			return nil
		})

		for {
			var req map[string]any
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			method, _ := req["method"].(string)
			id := req["id"]
			params := toStringSlice(req["params"])
			switch method {
			case "SUBSCRIBE":
				// Reply first, then send the events.
				var rejected bool
				for _, stream := range params {
					if s.reject != nil && s.reject(stream) {
						rejected = true
					}
				}
				if rejected {
					_ = conn.WriteJSON(map[string]any{
						"code": -1102, "msg": "Mandatory parameter was not sent.", "id": id,
					})
					continue
				}
				// Record the subscription before replying: the
				// client returns from Subscribe as soon as it
				// reads the reply, so the test must be able to
				// see the stream in s.subscribes right after.
				s.mu.Lock()
				s.subscribes = append(s.subscribes, params...)
				s.mu.Unlock()
				_ = conn.WriteJSON(map[string]any{"result": nil, "id": id})
				for _, stream := range params {
					switch {
					case strings.HasSuffix(stream, "@trade"):
						for i := 0; i < s.burst; i++ {
							_ = conn.WriteMessage(websocket.TextMessage,
								[]byte(`{"stream":"`+stream+`","data":`+tradeJSON+`}`))
							s.mu.Lock()
							s.sent++
							s.mu.Unlock()
						}
					case strings.Contains(stream, "@depth"):
						_ = conn.WriteMessage(websocket.TextMessage,
							[]byte(`{"stream":"`+stream+`","data":`+depthJSON+`}`))
						s.mu.Lock()
						s.sent++
						s.mu.Unlock()
					}
				}
				if s.closeFirst && connNo == 1 {
					// Let the client read the batch, then drop the
					// connection.
					time.Sleep(50 * time.Millisecond)
					_ = conn.Close()
					return
				}
			case "UNSUBSCRIBE":
				// Record before replying, for the same reason as
				// SUBSCRIBE above.
				s.mu.Lock()
				s.unsubscribes = append(s.unsubscribes, params...)
				s.mu.Unlock()
				_ = conn.WriteJSON(map[string]any{"result": nil, "id": id})
			}
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *testServer) url() string {
	return "ws://" + strings.TrimPrefix(s.srv.URL, "http://")
}

func toStringSlice(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if str, ok := item.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

// newClient returns a client pointed at the test server, with fast
// reconnects so the reconnect test does not wait.
func newClient(t *testing.T, s *testServer) *feed.Client {
	t.Helper()
	return feed.NewClient(feed.Config{
		URL:            s.url(),
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     50 * time.Millisecond,
	})
}

// ctx returns a context that times out, so a test never hangs on a
// missing server reply.
func ctx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// nextEvent reads one event, failing the test when none arrives.
func nextEvent(t *testing.T, c *feed.Client) feed.Event {
	t.Helper()
	select {
	case ev, ok := <-c.Events():
		require.True(t, ok, "events channel closed")
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event arrived")
		return feed.Event{}
	}
}

func TestSubscribeTrade(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))
	ev := nextEvent(t, c)
	require.Equal(t, feed.KindTrade, ev.Kind)
	require.Equal(t, "binance", ev.Trade.Exchange)
	require.Equal(t, "BTCUSDT", ev.Trade.Symbol)
	require.Equal(t, 50000.0, ev.Trade.Price)
	require.Equal(t, 0.01, ev.Trade.Quantity)
	// The payload says the buyer is not the market maker, so the
	// taker bought.
	require.Equal(t, tradewind.SideBuy, ev.Trade.Side)
	require.Equal(t, time.UnixMilli(1672515782136).UTC(), ev.Trade.Timestamp.UTC())
}

func TestSubscribeDepth(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	// Levels 0 means the default 20.
	require.NoError(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 0))
	ev := nextEvent(t, c)
	require.Equal(t, feed.KindDepth, ev.Kind)
	require.Equal(t, "binance", ev.Depth.Exchange)
	require.Equal(t, "BTCUSDT", ev.Depth.Symbol)
	require.Equal(t, []tradewind.Level{
		{Price: 49990, Quantity: 1.5},
		{Price: 49980, Quantity: 2},
	}, ev.Depth.Bids)
	require.Equal(t, []tradewind.Level{
		{Price: 50010, Quantity: 1},
		{Price: 50020, Quantity: 3},
	}, ev.Depth.Asks)

	s.mu.Lock()
	require.Contains(t, s.subscribes, "btcusdt@depth20")
	s.mu.Unlock()
}

func TestSubscribeDepthLevels(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 5))
	require.ErrorIs(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 7), feed.ErrInvalidDepthLevels)
	require.ErrorIs(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 100), feed.ErrInvalidDepthLevels)

	s.mu.Lock()
	require.Contains(t, s.subscribes, "btcusdt@depth5")
	require.NotContains(t, s.subscribes, "btcusdt@depth7")
	s.mu.Unlock()
}

func TestSubscribeInvalidSymbol(t *testing.T) {
	s := newTestServer(t)
	s.reject = func(stream string) bool {
		return strings.Contains(stream, "notreal")
	}
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	err := c.SubscribeTrade(ctx(t), "NOTREAL")
	require.Error(t, err)
	require.Contains(t, err.Error(), "feed: server rejected the request")
}

func TestSubscribeBeforeConnect(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	defer func() { _ = c.Close() }()

	require.ErrorIs(t, c.SubscribeTrade(ctx(t), "BTCUSDT"), feed.ErrNotConnected)
}

func TestConnectTwice(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.ErrorIs(t, c.Connect(ctx(t)), feed.ErrAlreadyConnected)
}

func TestReconnectAfterDrop(t *testing.T) {
	s := newTestServer(t)
	s.closeFirst = true
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))
	first := nextEvent(t, c)
	require.Equal(t, feed.KindTrade, first.Kind)

	// The server dropped the first connection. The client must
	// reconnect, resubscribe, and deliver a second trade.
	second := nextEvent(t, c)
	require.Equal(t, feed.KindTrade, second.Kind)
	require.Equal(t, 50000.0, second.Trade.Price)

	s.mu.Lock()
	require.Equal(t, 2, s.conns, "the client must have reconnected once")
	require.Len(t, s.subscribes, 2, "the trade stream must have been subscribed twice: once, then again after the reconnect")
	s.mu.Unlock()
}

// TestPingPong verifies the client answers the ping the server sends after the first subscribe, recording the pong.
func TestPingPong(t *testing.T) {
	ponged := make(chan struct{}, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		conn.SetPongHandler(func(string) error {
			select {
			case ponged <- struct{}{}:
			default:
			}
			return nil
		})
		for {
			var req map[string]any
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			if req["method"] == "SUBSCRIBE" {
				_ = conn.WriteJSON(map[string]any{"result": nil, "id": req["id"]})
				_ = conn.WriteControl(websocket.PingMessage, []byte("hello"), time.Now().Add(time.Second))
			}
		}
	}))
	defer srv.Close()

	c := feed.NewClient(feed.Config{URL: "ws://" + strings.TrimPrefix(srv.URL, "http://")})
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()
	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))

	select {
	case <-ponged:
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not answer the server ping with pong")
	}
}

func TestUnsubscribe(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))
	_ = nextEvent(t, c)
	require.NoError(t, c.UnsubscribeTrade(ctx(t), "BTCUSDT"))

	s.mu.Lock()
	require.Contains(t, s.unsubscribes, "btcusdt@trade")
	s.mu.Unlock()
}

func TestEventDropped(t *testing.T) {
	s := newTestServer(t)
	s.burst = 50
	c := feed.NewClient(feed.Config{
		URL:            s.url(),
		EventBuffer:    1,
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     50 * time.Millisecond,
	})
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))
	// The test never reads the events channel, so all but the first
	// of the 50 must drop.
	require.Eventually(t, func() bool {
		return c.Dropped() >= 40
	}, 5*time.Second, 10*time.Millisecond, "expected most of the burst to drop, got %d", c.Dropped())
}

func TestKindString(t *testing.T) {
	require.Equal(t, "trade", feed.KindTrade.String())
	require.Equal(t, "depth", feed.KindDepth.String())
	require.Equal(t, "unknown kind 99", feed.Kind(99).String())
}

// TestUnsubscribeDepth verifies both depth levels are unsubscribed
// in one call.
func TestUnsubscribeDepth(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	defer func() { _ = c.Close() }()

	require.NoError(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 5))
	require.NoError(t, c.SubscribeDepth(ctx(t), "BTCUSDT", 10))
	require.NoError(t, c.UnsubscribeDepth(ctx(t), "BTCUSDT"))

	s.mu.Lock()
	require.Contains(t, s.unsubscribes, "btcusdt@depth5")
	require.Contains(t, s.unsubscribes, "btcusdt@depth10")
	s.mu.Unlock()
}

// recordingLogger captures Warn calls so the test can see the
// reconnect loop log a failed dial.
type recordingLogger struct {
	mu   sync.Mutex
	warn []string
}

func (l *recordingLogger) Error(context.Context, string, ...any) {}
func (l *recordingLogger) Warn(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	l.warn = append(l.warn, msg)
	l.mu.Unlock()
}
func (l *recordingLogger) Info(context.Context, string, ...any) {}
func (l *recordingLogger) Activity(context.Context, string, string, string, string, map[string]any) {
}

func (l *recordingLogger) saw(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, msg := range l.warn {
		if strings.Contains(msg, sub) {
			return true
		}
	}
	return false
}

// TestReconnectBackoff kills the server after a successful connect
// and verifies the client keeps retrying the dial (logging each
// failure) instead of giving up or hanging.
func TestReconnectBackoff(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connMu sync.Mutex
	var serverConn *websocket.Conn
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		connMu.Lock()
		serverConn = conn
		connMu.Unlock()
		for {
			var req map[string]any
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			if req["method"] == "SUBSCRIBE" {
				_ = conn.WriteJSON(map[string]any{"result": nil, "id": req["id"]})
			}
		}
	}))

	logger := &recordingLogger{}
	tradewind.SetLogger(logger)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	c := feed.NewClient(feed.Config{
		URL:            "ws://" + strings.TrimPrefix(srv.URL, "http://"),
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     50 * time.Millisecond,
	})
	require.NoError(t, c.Connect(ctx(t)))
	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))

	// Kill the server: Close stops the listener so the client's reconnect dials are refused, and closing the live connection (the server no longer tracks it once hijacked, so CloseClientConnections would not reach it) makes the client notice the drop.
	srv.Close()
	connMu.Lock()
	if serverConn != nil {
		_ = serverConn.Close()
	}
	connMu.Unlock()
	require.Eventually(t, func() bool {
		return logger.saw("feed: reconnect failed")
	}, 5*time.Second, 10*time.Millisecond, "the client did not log a failed reconnect")

	// Close must still return promptly while the reconnect loop is
	// backing off.
	done := make(chan struct{})
	go func() {
		_ = c.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung while the reconnect loop was backing off")
	}
}

// TestReconnectBackoffPerInstanceLogger kills the server after a
// successful connect and verifies the reconnect warnings go to the
// logger set in Config, not to the process-global logger.
func TestReconnectBackoffPerInstanceLogger(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var connMu sync.Mutex
	var serverConn *websocket.Conn
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		connMu.Lock()
		serverConn = conn
		connMu.Unlock()
		for {
			var req map[string]any
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			if req["method"] == "SUBSCRIBE" {
				_ = conn.WriteJSON(map[string]any{"result": nil, "id": req["id"]})
			}
		}
	}))

	global := &recordingLogger{}
	tradewind.SetLogger(global)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	instance := &recordingLogger{}
	c := feed.NewClient(feed.Config{
		URL:            "ws://" + strings.TrimPrefix(srv.URL, "http://"),
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     50 * time.Millisecond,
		Logger:         instance,
	})
	require.NoError(t, c.Connect(ctx(t)))
	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))

	srv.Close()
	connMu.Lock()
	if serverConn != nil {
		_ = serverConn.Close()
	}
	connMu.Unlock()
	require.Eventually(t, func() bool {
		return instance.saw("feed: reconnect failed")
	}, 5*time.Second, 10*time.Millisecond, "the client did not log a failed reconnect to its own logger")
	assert.False(t, global.saw("feed: reconnect failed"), "the warning leaked to the global logger")

	// Close must still return promptly while the reconnect loop is
	// backing off.
	done := make(chan struct{})
	go func() {
		_ = c.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung while the reconnect loop was backing off")
	}
}

func TestClose(t *testing.T) {
	s := newTestServer(t)
	c := newClient(t, s)
	require.NoError(t, c.Connect(ctx(t)))
	require.NoError(t, c.SubscribeTrade(ctx(t), "BTCUSDT"))
	_ = nextEvent(t, c)

	require.NoError(t, c.Close())
	require.NoError(t, c.Close(), "Close is idempotent")

	select {
	case _, ok := <-c.Events():
		require.False(t, ok, "the events channel must close")
	case <-time.After(5 * time.Second):
		t.Fatal("the events channel did not close")
	}

	require.ErrorIs(t, c.SubscribeTrade(ctx(t), "BTCUSDT"), feed.ErrClosed)
	require.ErrorIs(t, c.Connect(ctx(t)), feed.ErrClosed)
}
