package feed

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/gorilla/websocket"
)

// wsRequest is a JSON control message sent to the server.
type wsRequest struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	ID     int64    `json:"id"`
}

// wsEnvelope is the shape of every message the server sends on the
// combined stream: either an event (a "stream" name plus "data") or
// a reply to a request (an "id" plus a "result" or an error "code").
type wsEnvelope struct {
	Stream string          `json:"stream"`
	Data   json.RawMessage `json:"data"`
	Result json.RawMessage `json:"result"`
	ID     *int64          `json:"id"`
	Code   *int            `json:"code"`
	Msg    string          `json:"msg"`
}

// Connect dials the server and starts the read loop. ctx is the
// client's lifetime: cancelling it shuts the client down for good,
// the same as Close. The first dial is not retried: a dial error is
// returned and the host retries Connect. Later drops reconnect
// automatically.
func (c *Client) Connect(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.conn != nil {
		c.mu.Unlock()
		return ErrAlreadyConnected
	}
	c.mu.Unlock()

	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = conn.Close()
		return ErrClosed
	}
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.conn = conn
	c.started = true
	c.mu.Unlock()

	c.setupConn(conn)
	c.wg.Add(1)
	go c.readLoop()
	return nil
}

// Close shuts the client down: it stops reconnects, closes the
// connection, waits for the read loop to exit, and closes the events
// channel. It is safe to call more than once.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	c.conn = nil
	started := c.started
	cancel := c.cancel
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		// Best effort: tell the server we are going, then drop the
		// connection. Either step may fail when the connection is
		// already dead; both are ignored.
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(time.Second))
		_ = conn.Close()
	}
	c.wg.Wait()
	if !started {
		c.closeEventsOnce.Do(func() { close(c.events) })
	}
	return nil
}

// dial opens one WebSocket connection to the configured URL.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, error) {
	dialer := &websocket.Dialer{HandshakeTimeout: c.cfg.DialTimeout}
	conn, _, err := dialer.DialContext(ctx, c.cfg.URL, nil)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// setupConn arms a fresh connection: a read limit, a read deadline,
// and a pong handler that refreshes the deadline. The server pings
// every 20 seconds; the default ping handler answers with pong, so a
// live connection keeps proving itself.
func (c *Client) setupConn(conn *websocket.Conn) {
	conn.SetReadLimit(1 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(c.cfg.PongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(c.cfg.PongWait))
	})
}

// getConn returns the live connection, or nil.
func (c *Client) getConn() *websocket.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn
}

// isDone reports whether the client has shut down.
func (c *Client) isDone() bool {
	c.mu.Lock()
	ctx := c.ctx
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return true
	}
	return ctx != nil && ctx.Err() != nil
}

// readLoop reads messages until the client shuts down. A read error
// means the connection is gone: it fails any waiting requests and
// reconnects, unless the client is done.
func (c *Client) readLoop() {
	defer c.wg.Done()
	defer c.closeEventsOnce.Do(func() { close(c.events) })

	conn := c.getConn()
	for conn != nil {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			c.failPending(err)
			if c.isDone() {
				return
			}
			tradewind.LogWarn(context.Background(),
				"feed: connection lost, reconnecting", "error", err.Error())
			conn = c.reconnect()
			continue
		}
		// Any frame proves the connection is alive.
		_ = conn.SetReadDeadline(time.Now().Add(c.cfg.PongWait))
		c.handleMessage(msg)
	}
}

// reconnect dials again with backoff until it succeeds or the client
// shuts down, then resubscribes every stream the host holds.
func (c *Client) reconnect() *websocket.Conn {
	backoff := c.cfg.InitialBackoff
	for {
		if c.isDone() {
			return nil
		}
		conn, err := c.dial(c.ctx)
		if err == nil {
			c.mu.Lock()
			c.conn = conn
			subs := make([]string, 0, len(c.subs))
			for stream := range c.subs {
				subs = append(subs, stream)
			}
			c.mu.Unlock()
			c.setupConn(conn)
			if len(subs) > 0 {
				if err := c.sendSubscribeOnly(subs); err != nil {
					tradewind.LogWarn(c.ctx,
						"feed: resubscribe after reconnect failed", "error", err.Error())
				}
			}
			return conn
		}
		tradewind.LogWarn(c.ctx,
			"feed: reconnect failed, retrying", "error", err.Error(), "backoff", backoff.String())
		if !c.sleepOrDone(backoff) {
			return nil
		}
		backoff *= 2
		if backoff > c.cfg.MaxBackoff {
			backoff = c.cfg.MaxBackoff
		}
	}
}

// sleepOrDone waits for d or for the client to shut down. It reports
// false when the client shut down.
func (c *Client) sleepOrDone(d time.Duration) bool {
	if c.ctx == nil {
		time.Sleep(d)
		return true
	}
	select {
	case <-c.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// sendRequest sends one control message and waits for the server's
// reply. The reply is matched by request id.
func (c *Client) sendRequest(ctx context.Context, method string, params []string) error {
	id := c.nextID()
	reply := make(chan subscribeResult, 1)
	c.pendingMu.Lock()
	c.pending[id] = reply
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	c.writeMu.Lock()
	conn := c.getConn()
	if conn == nil {
		c.writeMu.Unlock()
		return ErrNotConnected
	}
	err := conn.WriteJSON(wsRequest{Method: method, Params: params, ID: id})
	c.writeMu.Unlock()
	if err != nil {
		return err
	}

	select {
	case res := <-reply:
		return res.err
	case <-c.ctx.Done():
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sendSubscribeOnly sends a SUBSCRIBE for the given streams without
// waiting for the reply. The reconnect path uses it: there is no
// caller waiting, and a lost request is retried by the next
// reconnect.
func (c *Client) sendSubscribeOnly(streams []string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	conn := c.getConn()
	if conn == nil {
		return ErrNotConnected
	}
	return conn.WriteJSON(wsRequest{Method: "SUBSCRIBE", Params: streams, ID: c.nextID()})
}

// nextID returns the next request id.
func (c *Client) nextID() int64 {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	c.reqID++
	return c.reqID
}

// routeResponse delivers a server reply to the request waiting for
// it, if any.
func (c *Client) routeResponse(id int64, envelope wsEnvelope) {
	c.pendingMu.Lock()
	reply, ok := c.pending[id]
	c.pendingMu.Unlock()
	if !ok {
		return
	}
	var err error
	if envelope.Code != nil {
		err = &serverError{code: *envelope.Code, msg: envelope.Msg}
	}
	select {
	case reply <- subscribeResult{err: err}:
	default:
	}
}

// failPending unblocks every waiting request with err. The read loop
// calls it when the connection is lost, so no Subscribe call hangs
// on a dead connection.
func (c *Client) failPending(err error) {
	c.pendingMu.Lock()
	pending := c.pending
	c.pending = make(map[int64]chan subscribeResult)
	c.pendingMu.Unlock()
	for _, reply := range pending {
		select {
		case reply <- subscribeResult{err: err}:
		default:
		}
	}
}

// handleMessage routes one server message: an event goes to the host,
// a request reply goes to its waiter, anything else is ignored.
func (c *Client) handleMessage(msg []byte) {
	var envelope wsEnvelope
	if err := json.Unmarshal(msg, &envelope); err != nil {
		return
	}
	if envelope.Stream != "" {
		c.handleEvent(envelope)
		return
	}
	if envelope.ID != nil {
		c.routeResponse(*envelope.ID, envelope)
	}
}

// handleEvent converts one combined-stream event into a tradewind
// event and delivers it. Unknown streams (including the
// serverShutdown notice) are ignored.
func (c *Client) handleEvent(envelope wsEnvelope) {
	stream := envelope.Stream
	switch {
	case strings.HasSuffix(stream, "@trade"):
		var payload tradePayload
		if err := json.Unmarshal(envelope.Data, &payload); err != nil {
			return
		}
		trade, ok := payload.toTrade()
		if !ok {
			return
		}
		c.deliver(Event{Kind: KindTrade, Trade: trade})
	case strings.Contains(stream, "@depth"):
		var payload depthPayload
		if err := json.Unmarshal(envelope.Data, &payload); err != nil {
			return
		}
		c.deliver(Event{Kind: KindDepth, Depth: payload.toDepth(symbolOf(stream))})
	default:
		// serverShutdown and anything else: ignore. The server
		// closes the connection when it shuts down, and the client
		// reconnects.
	}
}
