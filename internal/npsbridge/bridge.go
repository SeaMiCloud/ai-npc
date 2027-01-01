// Package npsbridge connects the local AI-NPC listener to a legacy NPS bridge.
package npsbridge

import (
	"context"
	"crypto/md5" // Required by the NPS 0.26 wire protocol.
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	npsmux "github.com/SeaMiCloud/ai-npc/internal/npsbridge/mux"
	"github.com/golang/snappy"
	kcp "github.com/xtaci/kcp-go"
)

const (
	coreVersion   = "0.26.0"
	clientVersion = "0.26.38"
	timeout       = 10 * time.Second
	retryDelay    = 5 * time.Second
)

// Traffic counts application bytes across reconnects, before compression on
// send and after decompression on receive. It lives for the NPC process.
type Traffic struct {
	received, sent atomic.Uint64
}

func (t *Traffic) Totals() (received, sent uint64) {
	return t.received.Load(), t.sent.Load()
}

type countedWriter struct {
	dest  io.Writer
	total *atomic.Uint64
}

func (w countedWriter) Write(p []byte) (int, error) {
	n, err := w.dest.Write(p)
	w.total.Add(uint64(n))
	return n, err
}

// Run owns one client connection and retries until ctx is canceled.
// Status errors are safe to display in the management interface.
func Run(ctx context.Context, server, key, transport string, port int, status func(state, lastError string)) {
	new(Traffic).Run(ctx, server, key, transport, port, status)
}

func (t *Traffic) Run(ctx context.Context, server, key, transport string, port int, status func(state, lastError string)) {
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	status("connecting", "")
	for ctx.Err() == nil {
		var err error
		if transport == "account" {
			err = t.accountSession(ctx, server, key, target, status)
		} else {
			err = t.session(ctx, server, key, transport, target, status)
		}
		if ctx.Err() != nil {
			return
		}
		status("reconnecting", err.Error())
		timer := time.NewTimer(retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (t *Traffic) session(parent context.Context, server, key, transport, target string, status func(string, string)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	control, err := connect(ctx, server, key, transport, "main")
	if err != nil {
		return err
	}
	defer control.Close()
	stopControl := context.AfterFunc(ctx, func() { _ = control.Close() })
	defer stopControl()
	controlDone := make(chan struct{})
	go func() {
		defer close(controlDone)
		defer cancel()
		serveControl(control)
	}()
	defer func() {
		cancel()
		_ = control.Close()
		<-controlDone
	}()

	data, err := connect(ctx, server, key, transport, "chan")
	if err != nil {
		return err
	}
	tunnel := npsmux.NewMux(data, transport, 0)
	stopTunnel := context.AfterFunc(ctx, func() { _ = tunnel.Close() })
	defer stopTunnel()
	defer tunnel.Close()

	ready := time.NewTimer(timeout)
	defer ready.Stop()
	select {
	case <-tunnel.Ready():
	case <-tunnel.Done():
		return errors.New("NPS closed the data channel")
	case <-ctx.Done():
		return errors.New("NPS closed the control channel")
	case <-ready.C:
		return errors.New("NPS data channel did not respond")
	}
	status("connected", "")

	var streams sync.WaitGroup
	slots := make(chan struct{}, 64)
	defer func() {
		cancel()
		streams.Wait()
	}()
	for {
		stream, err := tunnel.Accept()
		if err != nil {
			return errors.New("NPS tunnel disconnected")
		}
		select {
		case slots <- struct{}{}:
			streams.Go(func() {
				defer func() { <-slots }()
				t.relay(ctx, stream, target)
			})
		default:
			_ = stream.Close()
		}
	}
}

func connect(ctx context.Context, server, key, transport, role string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var c net.Conn
	var err error
	switch transport {
	case "kcp":
		c, err = dialKCP(ctx, server)
	case "tcp":
		dialer := net.Dialer{KeepAlive: 5 * time.Second}
		c, err = dialer.DialContext(ctx, "tcp", server)
	default:
		return nil, errors.New("unsupported NPS transport")
	}
	if err != nil {
		return nil, errors.New("could not connect to NPS")
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	if err = handshake(c, key, role); err != nil {
		stop()
		_ = c.Close()
		return nil, err
	}
	if !stop() {
		_ = c.Close()
		return nil, errors.New("NPS handshake timed out")
	}
	return c, nil
}

func handshake(c net.Conn, key, role string) error {
	failed := errors.New("NPS handshake failed")
	if _, err := io.WriteString(c, "TST"); err != nil {
		return failed
	}
	if writeString(c, coreVersion) != nil || writeString(c, clientVersion) != nil {
		return failed
	}
	var version [32]byte
	if _, err := io.ReadFull(c, version[:]); err != nil {
		return failed
	}
	var digest [16]byte
	if _, err := hex.Decode(digest[:], version[:]); err != nil {
		return failed
	}
	hash := md5.Sum([]byte(key))
	if _, err := io.WriteString(c, hex.EncodeToString(hash[:])); err != nil {
		return failed
	}
	var reply [4]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return failed
	}
	switch string(reply[:]) {
	case "sucs":
		if _, err := io.WriteString(c, role); err == nil {
			return nil
		}
	case "vkey":
		return errors.New("NPS rejected the client key")
	}
	return failed
}

func dialKCP(ctx context.Context, server string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(server)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, errors.New("NPS host has no address")
	}
	ip := addresses[0]
	// Match the legacy resolver's IPv4 preference for dual-stack hosts.
	for _, address := range addresses {
		if address.IP.To4() != nil {
			ip = address
			break
		}
	}
	c, err := kcp.DialWithOptions(net.JoinHostPort(ip.String(), port), nil, 10, 3)
	if err != nil {
		return nil, err
	}
	configureKCP(c)
	return c, nil
}

func configureKCP(c *kcp.UDPSession) {
	c.SetStreamMode(true)
	c.SetWindowSize(1024, 1024)
	_ = c.SetReadBuffer(64 << 10)
	_ = c.SetWriteBuffer(64 << 10)
	c.SetNoDelay(1, 10, 2, 1)
	c.SetMtu(1600)
	c.SetACKNoDelay(true)
	c.SetWriteDelay(false)
}

func serveControl(c net.Conn) {
	var flag [4]byte
	for {
		if _, err := io.ReadFull(c, flag[:]); err != nil {
			return
		}
		switch string(flag[:]) {
		case "rlip":
			host := localIP(c)
			_ = c.SetWriteDeadline(time.Now().Add(timeout))
			err := writeString(c, host)
			_ = c.SetWriteDeadline(time.Time{})
			if err != nil {
				return
			}
		case "msg0":
			continue
		default:
			return
		}
	}
}

func localIP(c net.Conn) string {
	host, _, _ := net.SplitHostPort(c.LocalAddr().String())
	// KCP binds a wildcard UDP socket. Ask the OS which source address it
	// would select for this peer without sending a packet.
	if remote, ok := c.RemoteAddr().(*net.UDPAddr); ok && net.ParseIP(host).IsUnspecified() {
		probe, err := net.DialUDP("udp", nil, remote)
		if err == nil {
			host = probe.LocalAddr().(*net.UDPAddr).IP.String()
			_ = probe.Close()
		}
	}
	return host
}

func writeString(w io.Writer, s string) error {
	frame := binary.LittleEndian.AppendUint32(nil, uint32(len(s)))
	_, err := w.Write(append(frame, s...))
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > 32<<10 {
		return nil, errors.New("invalid NPS frame length")
	}
	body := make([]byte, size)
	_, err := io.ReadFull(r, body)
	return body, err
}

func (t *Traffic) relay(ctx context.Context, remote net.Conn, target string) {
	defer remote.Close()
	stopRemote := context.AfterFunc(ctx, func() { _ = remote.Close() })
	defer stopRemote()
	_ = remote.SetReadDeadline(time.Now().Add(timeout))
	body, err := readFrame(remote)
	if err != nil {
		return
	}
	_ = remote.SetReadDeadline(time.Time{})
	var link struct {
		Host, ConnType, ProtoVersion string
		Crypt, Compress, LocalProxy  bool
	}
	// NPS permits a bare port as shorthand for the client's loopback address.
	// Compare it to our configured port and always dial the fixed target below.
	_, port, _ := net.SplitHostPort(target)
	if json.Unmarshal(body, &link) != nil || (link.Host != target && link.Host != port) || link.ConnType != "tcp" ||
		link.LocalProxy || link.Crypt || link.ProtoVersion != "" {
		return
	}
	dialer := net.Dialer{Timeout: timeout}
	local, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return
	}
	defer local.Close()
	stopLocal := context.AfterFunc(ctx, func() { _ = local.Close() })
	defer stopLocal()
	var input io.Reader = remote
	var output io.Writer = remote
	if link.Compress {
		input = snappy.NewReader(remote)
		output = snappy.NewWriter(remote)
	}
	upstreamDone := make(chan struct{})
	go func() {
		defer close(upstreamDone)
		_, _ = io.Copy(countedWriter{local, &t.received}, input)
		// A closed NPS mux stream is closed in both directions.
		_ = local.Close()
	}()
	_, _ = io.Copy(countedWriter{output, &t.sent}, local)
	_ = remote.Close()
	_ = local.Close()
	<-upstreamDone
}
