package options

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// WsHandler handle raw websocket message
type WsHandler func(message []byte)

// ErrHandler handles errors
type ErrHandler func(err error)

// WsConfig webservice configuration
type WsConfig struct {
	Endpoint string
	Proxy    *string
}

func newWsConfig(endpoint string) *WsConfig {
	return &WsConfig{
		Endpoint: endpoint,
		Proxy:    getWsProxyUrl(),
	}
}

// WsTrafficSink receives per-connection byte accounting. Message gets the
// decompressed payload size; Wire gets the raw transport read bytes (TLS
// ciphertext for wss). Used by khk's baseline traffic monitor.
type WsTrafficSink interface {
	Message(payloadBytes int)
	Wire(bytes int)
}

// WsTrafficFactory, when set, creates one sink per websocket connection.
var WsTrafficFactory func(endpoint string) WsTrafficSink

type wsTrafficConn struct {
	net.Conn
	sink WsTrafficSink
}

func (c *wsTrafficConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.sink != nil {
		c.sink.Wire(n)
	}
	return n, err
}

var wsServe = func(cfg *WsConfig, handler WsHandler, errHandler ErrHandler) (doneC, stopC chan struct{}, err error) {
	proxy := http.ProxyFromEnvironment
	if cfg.Proxy != nil {
		u, err := url.Parse(*cfg.Proxy)
		if err != nil {
			return nil, nil, err
		}
		proxy = http.ProxyURL(u)
	}

	var sink WsTrafficSink
	if WsTrafficFactory != nil {
		sink = WsTrafficFactory(cfg.Endpoint)
	}
	Dialer := websocket.Dialer{
		Proxy:             proxy,
		HandshakeTimeout:  45 * time.Second,
		EnableCompression: true,
	}
	if sink != nil {
		Dialer.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &wsTrafficConn{Conn: conn, sink: sink}, nil
		}
	}

	c, _, err := Dialer.Dial(cfg.Endpoint, nil)
	if err != nil {
		return nil, nil, err
	}
	c.SetReadLimit(655350)
	doneC = make(chan struct{})
	stopC = make(chan struct{})
	go func() {
		// This function will exit either on error from
		// websocket.Conn.ReadMessage or when the stopC channel is
		// closed by the client.
		defer close(doneC)
		if WebsocketKeepalive {
			timeout := WebsocketTimeout
			if timeout <= 0 {
				timeout = 600 * time.Second
			}
			keepAlive(c, timeout, doneC)
		}
		// Wait for the stopC channel to be closed.  We do that in a
		// separate goroutine because ReadMessage is a blocking
		// operation.
		go func() {
			select {
			case <-stopC:
			case <-doneC:
			}
			_ = c.Close()
		}()
		for {
			_, message, err := c.ReadMessage()
			if err != nil {
				select {
				case <-stopC:
					// stopped by the caller: not a transport failure
				default:
					errHandler(err)
				}
				return
			}
			if sink != nil {
				sink.Message(len(message))
			}
			handler(message)
		}
	}()
	return
}

// keepAlive keeps the options stream's original server-ping model: the
// exchange sends periodic PING frames and we answer each with a PONG, updating
// lastResponse. The ticker closes the connection only after timeout without a
// server ping. lastResponse is accessed atomically and the ticker exits with
// doneC, removing both the data race and the goroutine leak.
func keepAlive(c *websocket.Conn, timeout time.Duration, doneC <-chan struct{}) {
	var lastResponse int64
	atomic.StoreInt64(&lastResponse, time.Now().UnixNano())

	c.SetPingHandler(func(pingData string) error {
		// Respond with Pong using the server's PING payload
		err := c.WriteControl(
			websocket.PongMessage,
			[]byte(pingData),
			time.Now().Add(WebsocketPongTimeout), // Short deadline to ensure timely response
		)
		if err != nil {
			return err
		}

		atomic.StoreInt64(&lastResponse, time.Now().UnixNano())

		return nil
	})

	go func() {
		ticker := time.NewTicker(timeout)
		defer ticker.Stop()
		for {
			select {
			case <-doneC:
				return
			case <-ticker.C:
				last := time.Unix(0, atomic.LoadInt64(&lastResponse))
				if time.Since(last) > timeout {
					_ = c.Close()
					return
				}
			}
		}
	}()
}
