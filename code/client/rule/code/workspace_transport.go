package code

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	codeHTTPTimeout        = 2 * time.Minute
	codeDialTimeout        = 5 * time.Second
	codeWSHandshakeTimeout = 10 * time.Second
	codeWSPingInterval     = 30 * time.Second
	codeWSReadTimeout      = 60 * time.Second
)

func newCodeHTTPClient(sockDir string) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: codeDialTimeout}
			return dialer.DialContext(ctx, "unix", sockDir)
		},
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          32,
	}
	return &http.Client{Transport: transport, Timeout: codeHTTPTimeout}
}

func keepWebsocketAlive(conn *websocket.Conn, pingInterval, readTimeout time.Duration) func() {
	if conn == nil {
		return func() {}
	}
	if pingInterval <= 0 {
		pingInterval = codeWSPingInterval
	}
	if readTimeout <= 0 {
		readTimeout = codeWSReadTimeout
	}
	conn.SetReadDeadline(time.Now().Add(readTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readTimeout))
	})
	done := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(codeDialTimeout)); err != nil {
					conn.Close()
					return
				}
			case <-done:
				return
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

func newCodeWebsocketDialer(sockDir string) websocket.Dialer {
	return websocket.Dialer{
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: codeDialTimeout}
			return dialer.DialContext(ctx, "unix", sockDir)
		},
		HandshakeTimeout: codeWSHandshakeTimeout,
	}
}
