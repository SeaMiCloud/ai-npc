package npsbridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	npsmux "github.com/SeaMiCloud/ai-npc/internal/npsbridge/mux"
	"github.com/golang/snappy"
	kcp "github.com/xtaci/kcp-go"
)

func TestEmbeddedNPCForwardsLocalHTTP(t *testing.T) {
	for _, transport := range []string{"tcp", "kcp"} {
		t.Run(transport, func(t *testing.T) {
			payload := bytes.Repeat([]byte("AI-NPC fixture\n"), 1<<17)
			web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/bridge/ws" {
					echoUpgrade(w)
					return
				}
				fmt.Fprint(w, r.URL.Path, "\n")
				_, _ = w.Write(payload)
			}))
			defer web.Close()
			target := strings.TrimPrefix(web.URL, "http://")
			_, portString, err := net.SplitHostPort(target)
			if err != nil {
				t.Fatal(err)
			}
			port, _ := strconv.Atoi(portString)

			listener := npsListener(t, transport)
			defer listener.Close()
			type peer struct {
				control net.Conn
				tunnel  *npsmux.Mux
				err     error
			}
			server := make(chan peer, 1)
			go func() {
				control, err := acceptRole(listener, "main", true)
				if err != nil {
					server <- peer{err: err}
					return
				}
				if _, err = io.WriteString(control, "rlip"); err == nil {
					var ip []byte
					ip, err = readFrame(control)
					if err == nil && !net.ParseIP(string(ip)).IsLoopback() {
						err = fmt.Errorf("unexpected reported local address %q", ip)
					}
				}
				if err != nil {
					_ = control.Close()
					server <- peer{err: err}
					return
				}
				data, err := acceptRole(listener, "chan", true)
				if err != nil {
					_ = control.Close()
					server <- peer{err: err}
					return
				}
				server <- peer{control: control, tunnel: npsmux.NewMux(data, transport, 0)}
			}()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			states := make(chan string, 8)
			traffic := new(Traffic)
			done := make(chan struct{})
			go func() {
				defer close(done)
				traffic.Run(ctx, listener.Addr().String(), "fixture-key", transport, port, func(state, reason string) {
					states <- state
				})
			}()
			if state := receive(t, states); state != "connecting" {
				t.Fatalf("initial state = %s", state)
			}
			remote := receive(t, server)
			if remote.err != nil {
				t.Fatal(remote.err)
			}
			defer remote.control.Close()
			defer remote.tunnel.Close()
			if state := receive(t, states); state != "connected" {
				t.Fatalf("handshake state = %s", state)
			}

			for _, linkConfig := range []struct {
				host       string
				compressed bool
			}{
				{host: target},
				{host: portString},
				{host: target, compressed: true},
			} {
				stream, err := remote.tunnel.NewConn()
				if err != nil {
					t.Fatal(err)
				}
				defer stream.Close()
				_ = stream.SetDeadline(time.Now().Add(timeout))
				link, _ := json.Marshal(map[string]any{"Host": linkConfig.host, "ConnType": "tcp", "Compress": linkConfig.compressed})
				if err := writeString(stream, string(link)); err != nil {
					t.Fatal(err)
				}
				var input io.Reader = stream
				var output io.Writer = stream
				if linkConfig.compressed {
					input = snappy.NewReader(stream)
					output = snappy.NewWriter(stream)
				}
				if _, err := io.WriteString(output, "GET /test HTTP/1.1\r\nHost: local\r\nConnection: close\r\n\r\n"); err != nil {
					t.Fatal(err)
				}
				response, err := http.ReadResponse(bufio.NewReader(input), nil)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				_ = response.Body.Close()
				if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(body, append([]byte("/test\n"), payload...)) {
					t.Fatalf("bad forwarded response: status %d, %d bytes, %v", response.StatusCode, len(body), err)
				}
			}

			if received, sent := traffic.Totals(); received == 0 || sent < uint64(3*len(payload)) {
				t.Fatalf("incorrect application traffic: %d received, %d sent", received, sent)
			}
			for _, host := range []string{"127.0.0.1:1", "1"} {
				stream, err := remote.tunnel.NewConn()
				if err != nil {
					t.Fatal(err)
				}
				defer stream.Close()
				_ = stream.SetReadDeadline(time.Now().Add(timeout))
				link, _ := json.Marshal(map[string]string{"Host": host, "ConnType": "tcp"})
				if err := writeString(stream, string(link)); err != nil {
					t.Fatal(err)
				}
				if _, err := stream.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("stream for a different target was not closed: %v", err)
				}
			}

			socket, err := remote.tunnel.NewConn()
			if err != nil {
				t.Fatal(err)
			}
			defer socket.Close()
			_ = socket.SetDeadline(time.Now().Add(timeout))
			link, _ := json.Marshal(map[string]string{"Host": target, "ConnType": "tcp"})
			if err := writeString(socket, string(link)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(socket, "GET /bridge/ws HTTP/1.1\r\nHost: local\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(socket)
			upgrade, err := http.ReadResponse(reader, nil)
			if err != nil {
				t.Fatal(err)
			}
			if upgrade.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("upgrade status = %d", upgrade.StatusCode)
			}
			if _, err := io.WriteString(socket, "live"); err != nil {
				t.Fatal(err)
			}
			data := make([]byte, 4)
			if _, err := io.ReadFull(reader, data); err != nil || string(data) != "live" {
				t.Fatalf("bidirectional upgrade payload = %q, %v", data, err)
			}

			// Dropping the server connection updates state, and cancellation
			// during the retry interval stops the worker promptly.
			if transport == "kcp" {
				if _, err := io.WriteString(remote.control, "clse"); err != nil {
					t.Fatal(err)
				}
			} else {
				_ = remote.tunnel.Close()
			}
			if state := receive(t, states); state != "reconnecting" {
				t.Fatalf("disconnection state = %s", state)
			}
			cancel()
			receive(t, done)
		})
	}
}

func echoUpgrade(w http.ResponseWriter) {
	c, buffer, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	_, _ = buffer.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
	if buffer.Flush() == nil {
		_, _ = io.CopyN(c, buffer, 4)
	}
}

func TestEmbeddedNPCReportsRejectedKey(t *testing.T) {
	listener := npsListener(t, "tcp")
	defer listener.Close()
	serverDone := make(chan error, 1)
	go func() {
		_, err := acceptRole(listener, "", false)
		serverDone <- err
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	states := make(chan [2]string, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, listener.Addr().String(), "fixture-key", "tcp", 59900, func(state, reason string) {
			states <- [2]string{state, reason}
		})
	}()
	if err := receive(t, serverDone); err != nil {
		t.Fatal(err)
	}
	receive(t, states)
	if state := receive(t, states); state != [2]string{"reconnecting", "NPS rejected the client key"} {
		t.Fatalf("rejection state = %v", state)
	}
	cancel()
	receive(t, done)
}

func npsListener(t *testing.T, transport string) net.Listener {
	t.Helper()
	var listener net.Listener
	var err error
	if transport == "kcp" {
		listener, err = kcp.ListenWithOptions("127.0.0.1:0", nil, 10, 3)
	} else {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

func acceptRole(listener net.Listener, role string, accept bool) (net.Conn, error) {
	c, err := listener.Accept()
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = c.Close()
		}
	}()
	if session, ok := c.(*kcp.UDPSession); ok {
		configureKCP(session)
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	flag := make([]byte, 3)
	if _, err := io.ReadFull(c, flag); err != nil || string(flag) != "TST" {
		return nil, fmt.Errorf("test flag %q: %v", flag, err)
	}
	for _, want := range []string{"0.26.0", "0.26.38"} {
		value, err := readFrame(c)
		if err != nil || string(value) != want {
			return nil, fmt.Errorf("version %q: %v", value, err)
		}
	}
	version := md5.Sum([]byte("0.26.0"))
	if _, err := io.WriteString(c, hex.EncodeToString(version[:])); err != nil {
		return nil, err
	}
	var key [32]byte
	digest := md5.Sum([]byte("fixture-key"))
	if _, err := io.ReadFull(c, key[:]); err != nil || string(key[:]) != hex.EncodeToString(digest[:]) {
		return nil, fmt.Errorf("unexpected test client key digest: %v", err)
	}
	if !accept {
		_, err := io.WriteString(c, "vkey")
		return nil, err
	}
	if _, err := io.WriteString(c, "sucs"); err != nil {
		return nil, err
	}
	flag = make([]byte, 4)
	if _, err := io.ReadFull(c, flag); err != nil || string(flag) != role {
		return nil, fmt.Errorf("role %q: %v", flag, err)
	}
	_ = c.SetDeadline(time.Time{})
	keep = true
	return c, nil
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for NPS fixture")
		var zero T
		return zero
	}
}
