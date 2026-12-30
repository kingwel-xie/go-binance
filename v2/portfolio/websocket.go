package portfolio

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsReadLimit = 65535 * 100
	// wsControlWriteWait bounds how long writing a ping/pong control frame may block.
	wsControlWriteWait = 10 * time.Second
)

// WsHandler handle raw websocket message
type WsHandler func(message []byte)

// ErrHandler handles errors
type ErrHandler func(err error)

// WsConfig webservice configuration
type WsConfig struct {
	Endpoint string
}

func newWsConfig(endpoint string) *WsConfig {
	return &WsConfig{
		Endpoint: endpoint,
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

// WsCompression enables RFC 7692 permessage-deflate negotiation using gorilla's
// no-context-takeover offer. Off by default; set from khk config.
var WsCompression bool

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
	var sink WsTrafficSink
	if WsTrafficFactory != nil {
		sink = WsTrafficFactory(cfg.Endpoint)
	}
	Dialer := websocket.Dialer{
		Proxy:             http.ProxyFromEnvironment,
		HandshakeTimeout:  45 * time.Second,
		EnableCompression: WsCompression,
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
	c.SetReadLimit(wsReadLimit)
	doneC = make(chan struct{})
	stopC = make(chan struct{})
	go func() {
		// This function will exit either on error from
		// websocket.Conn.ReadMessage or when the stopC channel is
		// closed by the client.
		defer close(doneC)
		timeout := WebsocketTimeout
		keepalive := WebsocketKeepalive
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		var pingErrC <-chan error
		if keepalive {
			pingErrC = keepAlive(c, timeout, doneC)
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
			if keepalive {
				_ = c.SetReadDeadline(time.Now().Add(timeout))
			}
			_, message, err := c.ReadMessage()
			if err != nil {
				if pingErrC != nil {
					select {
					case werr := <-pingErrC:
						err = werr
					default:
					}
				}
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

// keepAlive pings the connection periodically and closes it when no frame
// (data, ping or pong) has arrived for timeout. The read deadline is renewed
// by the reader loop on every message as well as by the handlers below, so a
// healthy stream is never closed by a pong/ticker race. On a ping write failure
// the connection is closed and the real error is handed to the read loop.
func keepAlive(c *websocket.Conn, timeout time.Duration, doneC <-chan struct{}) <-chan error {
	errC := make(chan error, 1)
	renew := func() {
		_ = c.SetReadDeadline(time.Now().Add(timeout))
	}
	renew()

	c.SetPingHandler(func(pingData string) error {
		renew()
		err := c.WriteControl(websocket.PongMessage, []byte(pingData), time.Now().Add(wsControlWriteWait))
		if err == websocket.ErrCloseSent {
			return nil
		}
		return err
	})
	c.SetPongHandler(func(string) error {
		renew()
		return nil
	})

	interval := timeout / 2
	if interval <= 0 {
		interval = timeout
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-doneC:
				return
			case <-ticker.C:
				if err := c.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsControlWriteWait)); err != nil {
					select {
					case errC <- err:
					default:
					}
					_ = c.Close()
					return
				}
			}
		}
	}()
	return errC
}
