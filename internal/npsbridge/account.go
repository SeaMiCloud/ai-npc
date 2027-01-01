package npsbridge

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/websocket"
)

func (t *Traffic) accountSession(parent context.Context, server, key, target string, status func(string, string)) error {
	cfg, err := websocket.NewConfig("wss://"+server+"/channel", "https://"+server)
	if err != nil {
		return errors.New("invalid account gateway")
	}
	cfg.Header.Set("Authorization", "Bearer "+key)
	cfg.Header.Set("X-AIC-SSO", "1")
	dial, cancelDial := context.WithTimeout(parent, timeout)
	ws, err := cfg.DialContext(dial)
	cancelDial()
	if err != nil {
		return errors.New("account gateway unavailable or pairing revoked")
	}
	defer func() { _ = ws.Close() }()
	ws.PayloadType = websocket.BinaryFrame
	s, err := yamux.Server(ws, nil)
	if err != nil {
		return errors.New("account tunnel unavailable")
	}
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	var streams sync.WaitGroup
	defer func() { cancel(); stop(); _ = s.Close(); streams.Wait() }()
	slots := make(chan struct{}, 64)
	status("connected", "")
	for {
		stream, err := s.Accept()
		if err != nil {
			return errors.New("account tunnel disconnected")
		}
		select {
		case slots <- struct{}{}:
			streams.Go(func() {
				defer func() { <-slots }()
				local, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", target)
				if err != nil {
					_ = stream.Close()
					return
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, _ = io.Copy(countedWriter{local, &t.received}, stream)
					_ = local.Close()
				}()
				_, _ = io.Copy(countedWriter{stream, &t.sent}, local)
				_ = stream.Close()
				_ = local.Close()
				<-done
			})
		default:
			_ = stream.Close()
		}
	}
}
