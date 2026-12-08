// Package feed is a market-data feed client for the public Binance
// WebSocket streams. It connects to wss://stream.binance.com:9443,
// subscribes to Trade and Depth streams, and delivers tradewind.Trade
// and tradewind.Depth events to the host.
//
// Public streams only: no API keys, no auth, no order placement, no
// backfill. Binance only. Events always carry Exchange "binance", even
// when Config.URL points elsewhere. A connection is valid for 24 hours; when the
// server closes it, or any read fails, the client reconnects with
// backoff and resubscribes automatically.
//
// The server sends a ping frame every 20 seconds; the client answers
// with pong. If no frame arrives for PongWait (default 60s) the
// connection is treated as dead and the client reconnects.
//
// Events are delivered on the channel from Events. If the host reads
// slowly and the channel fills, the newest event is dropped and the
// drop is counted (see Dropped). A slow host never blocks the read
// loop.
//
// Reconnects are reported through the logger set in Config, or the
// library logger installed with tradewind.SetLogger when none was
// set; with neither set the client is silent. Dropped events are not
// logged, only counted (see Dropped).
package feed

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/gorilla/websocket"
)

// DefaultURL is the Binance combined-stream endpoint the client dials
// when Config.URL is empty.
const DefaultURL = "wss://stream.binance.com:9443/stream"

var (
	// ErrNotConnected is returned when a subscription is attempted
	// before Connect, or after the client has shut down.
	ErrNotConnected = errors.New("feed: client is not connected; call Connect first")
	// ErrAlreadyConnected is returned when Connect is called on a
	// client that already has a live connection.
	ErrAlreadyConnected = errors.New("feed: client is already connected")
	// ErrClosed is returned when an operation is attempted on a client
	// that has been closed.
	ErrClosed = errors.New("feed: client is closed")
	// ErrEmptySymbol is returned when a subscription names an empty
	// symbol.
	ErrEmptySymbol = errors.New("feed: symbol is empty")
	// ErrInvalidDepthLevels is returned when SubscribeDepth is called
	// with levels other than 5, 10 or 20.
	ErrInvalidDepthLevels = errors.New("feed: depth levels must be 5, 10 or 20")
)

// Kind tags a feed Event as a trade or a top-of-book depth snapshot, matching which of the Event's Trade or Depth fields is set.
type Kind int

// Event kinds.
const (
	KindTrade Kind = iota + 1
	// KindDepth is a top-of-book snapshot (partial book depth).
	KindDepth
)

// String renders KindTrade as "trade" and KindDepth as "depth", and any other Kind value as "unknown kind N".
func (k Kind) String() string {
	switch k {
	case KindTrade:
		return "trade"
	case KindDepth:
		return "depth"
	default:
		return fmt.Sprintf("unknown kind %d", int(k))
	}
}

// Event is one market-data event delivered to the host; exactly one of Trade and Depth is set, matching Kind.
type Event struct {
	Kind  Kind
	Trade tradewind.Trade
	Depth tradewind.Depth
}

// Config tunes a client, with zero values taking the documented defaults.
type Config struct {
	// URL is the WebSocket endpoint to dial. Default DefaultURL.
	URL string
	// DialTimeout bounds a single dial attempt. Default 10s.
	DialTimeout time.Duration
	// InitialBackoff is the wait before the first reconnect attempt.
	// It doubles after each failure. Default 1s.
	InitialBackoff time.Duration
	// MaxBackoff caps the reconnect wait. Default 30s.
	MaxBackoff time.Duration
	// EventBuffer is the capacity of the channel from Events.
	// Default 128.
	EventBuffer int
	// PongWait is how long the client waits for any frame before it
	// treats the connection as dead and reconnects. The server pings
	// every 20 seconds, so this must stay above that. Default 60s.
	PongWait time.Duration
	// Logger is the logger the client writes reconnect warnings to.
	// Without one it writes to the process-global logger installed
	// with tradewind.SetLogger, and with neither set it is silent.
	Logger tradewind.Logger
}

func (c Config) withDefaults() Config {
	if c.URL == "" {
		c.URL = DefaultURL
	}
	if c.DialTimeout <= 0 {
		c.DialTimeout = 10 * time.Second
	}
	if c.InitialBackoff <= 0 {
		c.InitialBackoff = time.Second
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 30 * time.Second
	}
	if c.EventBuffer <= 0 {
		c.EventBuffer = 128
	}
	if c.PongWait <= 0 {
		c.PongWait = 60 * time.Second
	}
	return c
}

// Client is a market-data feed client. One client, one connection;
// cancelling the context passed to Connect shuts the client down for
// good, the same as Close. Create a new client to connect again.
// The zero value is not usable; use NewClient.
type Client struct {
	cfg Config

	mu     sync.Mutex
	conn   *websocket.Conn
	subs   map[string]struct{}
	closed bool

	writeMu sync.Mutex

	pendingMu sync.Mutex
	reqID     int64
	pending   map[int64]chan subscribeResult

	events  chan Event
	dropped atomic.Uint64

	// ctx is a lifetime context, derived from the context passed to
	// Connect: it is cancelled by Close and exists only to stop the
	// client's background goroutines. It never carries a request scope;
	// every method takes its own context.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	closeEventsOnce sync.Once
	started         bool
}

type subscribeResult struct {
	err error
}

// NewClient returns a client that is not yet connected. Call Connect
// to dial, then SubscribeTrade or SubscribeDepth.
func NewClient(cfg Config) *Client {
	cfg = cfg.withDefaults()
	return &Client{
		cfg:     cfg,
		subs:    make(map[string]struct{}),
		pending: make(map[int64]chan subscribeResult),
		events:  make(chan Event, cfg.EventBuffer),
	}
}

// logWarn writes a reconnect warning to the logger set in Config, or
// to the process-global logger installed with tradewind.SetLogger
// when none was set; with neither set the entry is dropped.
func (c *Client) logWarn(ctx context.Context, msg string, args ...any) {
	if c.cfg.Logger != nil {
		c.cfg.Logger.Warn(ctx, msg, args...)

		return
	}
	tradewind.LogWarn(ctx, msg, args...)
}

// Events returns the channel the client delivers events on. The
// channel closes when the client shuts down.
func (c *Client) Events() <-chan Event {
	return c.events
}

// Dropped returns how many events were dropped because the host read
// too slowly and the events channel was full.
func (c *Client) Dropped() uint64 {
	return c.dropped.Load()
}

// SubscribeTrade subscribes to the trade stream for a symbol, for
// example "BTCUSDT" (case does not matter). The stream name sent to
// the server is lowercase. The subscription survives reconnects: the
// client resubscribes automatically after it reconnects.
//
// SubscribeTrade returns an error only for local problems (empty
// symbol, not connected, closed client) or when the server rejects
// the stream. If the connection drops while the call waits for the
// server, it returns an error, but the stream stays subscribed and
// the reconnect resends it.
func (c *Client) SubscribeTrade(ctx context.Context, symbol string) error {
	stream, err := tradeStream(symbol)
	if err != nil {
		return err
	}
	return c.subscribe(ctx, stream)
}

// SubscribeDepth subscribes to the partial-book depth stream for a
// symbol, for example "BTCUSDT" (case does not matter). Levels is the
// number of price levels on each side: 5, 10 or 20; 0 means 20. The
// server pushes a fresh top-of-book snapshot every second (every
// 100ms when the stream name carries @100ms, which this client does
// not request). The subscription survives reconnects, like
// SubscribeTrade.
func (c *Client) SubscribeDepth(ctx context.Context, symbol string, levels int) error {
	if levels == 0 {
		levels = 20
	}
	if levels != 5 && levels != 10 && levels != 20 {
		return ErrInvalidDepthLevels
	}
	stream, err := depthStream(symbol, levels)
	if err != nil {
		return err
	}
	return c.subscribe(ctx, stream)
}

// UnsubscribeTrade removes the trade subscription for a symbol. The
// depth subscription for the same symbol, if any, is untouched.
func (c *Client) UnsubscribeTrade(ctx context.Context, symbol string) error {
	stream, err := tradeStream(symbol)
	if err != nil {
		return err
	}
	return c.unsubscribe(ctx, stream)
}

// UnsubscribeDepth removes the depth subscription for a symbol. The
// trade subscription for the same symbol, if any, is untouched.
func (c *Client) UnsubscribeDepth(ctx context.Context, symbol string) error {
	if strings.TrimSpace(symbol) == "" {
		return ErrEmptySymbol
	}
	// The host may have subscribed with 5, 10 or 20 levels. Remove
	// every depth stream for the symbol instead of guessing the level.
	return c.unsubscribeDepth(ctx, symbol)
}

func tradeStream(symbol string) (string, error) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return "", ErrEmptySymbol
	}
	return strings.ToLower(symbol) + "@trade", nil
}

func depthStream(symbol string, levels int) (string, error) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return "", ErrEmptySymbol
	}
	return fmt.Sprintf("%s@depth%d", strings.ToLower(symbol), levels), nil
}

func (c *Client) depthStreams(symbol string) []string {
	prefix := strings.ToLower(strings.TrimSpace(symbol)) + "@depth"
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for stream := range c.subs {
		if strings.HasPrefix(stream, prefix) {
			out = append(out, stream)
		}
	}
	return out
}

func (c *Client) subscribe(ctx context.Context, stream string) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.conn == nil {
		c.mu.Unlock()
		return ErrNotConnected
	}
	c.subs[stream] = struct{}{}
	c.mu.Unlock()

	if err := c.sendRequest(ctx, "SUBSCRIBE", []string{stream}); err != nil {
		// A server rejection means the stream is not wanted; drop it
		// so reconnects do not retry a stream the server refused. A
		// transport error keeps the stream: the reconnect resends it.
		var serverErr *serverError
		if errors.As(err, &serverErr) {
			c.mu.Lock()
			delete(c.subs, stream)
			c.mu.Unlock()
		}
		return err
	}
	return nil
}

// unsubscribe sends the UNSUBSCRIBE request and forgets the stream
// once the request is written. A transport error keeps the stream,
// so the reconnect resubscribes it.
func (c *Client) unsubscribe(ctx context.Context, stream string) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.conn == nil {
		c.mu.Unlock()
		return ErrNotConnected
	}
	c.mu.Unlock()

	if err := c.sendRequest(ctx, "UNSUBSCRIBE", []string{stream}); err != nil {
		return err
	}
	c.mu.Lock()
	delete(c.subs, stream)
	c.mu.Unlock()
	return nil
}

func (c *Client) unsubscribeDepth(ctx context.Context, symbol string) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.conn == nil {
		c.mu.Unlock()
		return ErrNotConnected
	}
	c.mu.Unlock()

	streams := c.depthStreams(symbol)
	if len(streams) == 0 {
		return nil
	}
	if err := c.sendRequest(ctx, "UNSUBSCRIBE", streams); err != nil {
		return err
	}
	c.mu.Lock()
	for _, stream := range streams {
		delete(c.subs, stream)
	}
	c.mu.Unlock()
	return nil
}

// deliver hands an event to the host, dropping it when the events
// channel is full.
func (c *Client) deliver(ev Event) {
	select {
	case c.events <- ev:
	default:
		c.dropped.Add(1)
	}
}

type serverError struct {
	code int
	msg  string
}

// Error formats a server rejection as "feed: server rejected the request (code N): message", carrying the code and message the server returned.
func (e *serverError) Error() string {
	return fmt.Sprintf("feed: server rejected the request (code %d): %s", e.code, e.msg)
}

// tradePayload is the Binance trade event payload.
//
// Every key gets its own field, even the ones the client ignores:
// encoding/json matches keys case-insensitively, so "E" (event time)
// would otherwise collide with "e" (event type), "T" (trade time)
// with "t" (trade id), and "M" (ignore) with "m" (maker flag) —
// silently overwriting the wrong field or failing to unmarshal.
type tradePayload struct {
	Event     string `json:"e"`
	EventTime int64  `json:"E"`
	Symbol    string `json:"s"`
	TradeID   int64  `json:"t"`
	Price     string `json:"p"`
	Quantity  string `json:"q"`
	TradeTime int64  `json:"T"`
	Maker     bool   `json:"m"`
	Ignore    bool   `json:"M"`
}

// toTrade converts a trade payload into a tradewind.Trade; the side follows the maker flag: when the buyer is the market maker, the taker sold.
func (p tradePayload) toTrade() (tradewind.Trade, bool) {
	price, err := strconv.ParseFloat(p.Price, 64)
	if err != nil {
		return tradewind.Trade{}, false
	}
	qty, err := strconv.ParseFloat(p.Quantity, 64)
	if err != nil {
		return tradewind.Trade{}, false
	}
	side := tradewind.SideBuy
	if p.Maker {
		side = tradewind.SideSell
	}
	return tradewind.Trade{
		Exchange:  "binance",
		Symbol:    strings.ToUpper(p.Symbol),
		Price:     price,
		Quantity:  qty,
		Side:      side,
		Timestamp: time.UnixMilli(p.TradeTime),
	}, true
}

// depthPayload is the Binance partial-book depth payload: a snapshot
// of the top levels, not a delta.
type depthPayload struct {
	LastUpdateID int64       `json:"lastUpdateId"`
	Bids         [][2]string `json:"bids"`
	Asks         [][2]string `json:"asks"`
}

// toDepth converts a depth payload into a tradewind.Depth. The
// snapshot carries no timestamp, so the receive time is used.
// Levels that do not parse are skipped; the rest of the snapshot is
// still delivered.
func (p depthPayload) toDepth(symbol string) tradewind.Depth {
	parse := func(levels [][2]string) []tradewind.Level {
		out := make([]tradewind.Level, 0, len(levels))
		for _, level := range levels {
			price, err := strconv.ParseFloat(level[0], 64)
			if err != nil {
				continue
			}
			qty, err := strconv.ParseFloat(level[1], 64)
			if err != nil {
				continue
			}
			out = append(out, tradewind.Level{Price: price, Quantity: qty})
		}
		return out
	}
	return tradewind.Depth{
		Exchange:  "binance",
		Symbol:    strings.ToUpper(symbol),
		Bids:      parse(p.Bids),
		Asks:      parse(p.Asks),
		Timestamp: time.Now(),
	}
}

// symbolOf returns the symbol part of a stream name, for example
// "btcusdt" for "btcusdt@depth20".
func symbolOf(stream string) string {
	if i := strings.Index(stream, "@"); i >= 0 {
		return stream[:i]
	}
	return stream
}
