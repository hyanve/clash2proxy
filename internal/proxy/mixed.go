package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"clash2proxy/internal/core"
	"clash2proxy/internal/model"
	"clash2proxy/internal/store"
)

type ListenerManager struct {
	auth       *Authenticator
	guard      *TargetGuard
	dispatcher *Dispatcher
	state      store.StateStore
	geo        *core.GeoResolver

	mu      sync.Mutex
	servers map[int64]*runningListener
}

type runningListener struct {
	cfg model.ProxyListener
	ln  net.Listener
}

func NewListenerManager(auth *Authenticator, guard *TargetGuard, dispatcher *Dispatcher, state store.StateStore) *ListenerManager {
	return &ListenerManager{
		auth:       auth,
		guard:      guard,
		dispatcher: dispatcher,
		state:      state,
		servers:    make(map[int64]*runningListener),
	}
}

func (m *ListenerManager) SetGeoResolver(geo *core.GeoResolver) {
	m.geo = geo
}

// Reconcile starts, restarts, or stops listeners to match the desired DB configurations.
func (m *ListenerManager) Reconcile(configs []model.ProxyListener) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	desired := make(map[int64]model.ProxyListener, len(configs))
	for _, cfg := range configs {
		if cfg.Enabled {
			desired[cfg.ID] = cfg
		}
	}

	// Stop removed or changed listeners
	for id, rl := range m.servers {
		newCfg, ok := desired[id]
		if !ok || listenerChanged(rl.cfg, newCfg) {
			_ = rl.ln.Close()
			delete(m.servers, id)
		}
	}

	// Start new/changed listeners
	var firstErr error
	for id, cfg := range desired {
		if _, running := m.servers[id]; running {
			continue
		}
		ln, err := openListener(cfg)
		if err != nil {
			log.Printf("[proxy] failed to listen on %s (%s): %v", cfg.ListenAddr, cfg.Name, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		rl := &runningListener{cfg: cfg, ln: ln}
		m.servers[id] = rl
		go m.serveLoop(rl)
		log.Printf("[proxy] listening on %s (%s, tls=%v)", cfg.ListenAddr, cfg.Name, cfg.TLSEnabled)
	}
	return firstErr
}

func (m *ListenerManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, rl := range m.servers {
		_ = rl.ln.Close()
		delete(m.servers, id)
	}
}

func listenerChanged(a, b model.ProxyListener) bool {
	return a.ListenAddr != b.ListenAddr ||
		a.TLSEnabled != b.TLSEnabled ||
		a.TLSCertPEM != b.TLSCertPEM ||
		a.TLSKeyPEM != b.TLSKeyPEM ||
		a.DefaultPoolID != b.DefaultPoolID ||
		a.DefaultRegion != b.DefaultRegion
}

func openListener(cfg model.ProxyListener) (net.Listener, error) {
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, err
	}
	if cfg.TLSEnabled {
		if cfg.TLSCertPEM == "" || cfg.TLSKeyPEM == "" {
			_ = ln.Close()
			return nil, errors.New("TLS enabled but cert/key PEM is empty")
		}
		cert, err := tls.X509KeyPair([]byte(cfg.TLSCertPEM), []byte(cfg.TLSKeyPEM))
		if err != nil {
			_ = ln.Close()
			return nil, fmt.Errorf("load TLS key pair: %w", err)
		}
		ln = tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		})
	}
	return ln, nil
}

func (m *ListenerManager) serveLoop(rl *runningListener) {
	for {
		conn, err := rl.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go m.handleConn(conn, rl.cfg)
	}
}

func (m *ListenerManager) handleConn(conn net.Conn, cfg model.ProxyListener) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))

	br := bufio.NewReader(conn)
	first, err := br.Peek(1)
	if err != nil {
		return
	}
	if first[0] == 0x05 {
		m.handleSOCKS5(conn, br, cfg)
	} else {
		m.handleHTTP(conn, br, cfg)
	}
}

func clientHost(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	h, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return h
}

// --- SOCKS5 Handler (RFC 1928 + RFC 1929) ---

func (m *ListenerManager) handleSOCKS5(conn net.Conn, br *bufio.Reader, cfg model.ProxyListener) {
	start := time.Now()
	clientIP := clientHost(conn.RemoteAddr())

	// 1. Greeting: VER(1) NMETHODS(1) METHODS(N)
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(br, hdr); err != nil || hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}

	hasUserPass := false
	hasNoAuth := false
	for _, meth := range methods {
		if meth == 0x02 {
			hasUserPass = true
		} else if meth == 0x00 {
			hasNoAuth = true
		}
	}

	var rawUser, password string
	if hasUserPass {
		_, _ = conn.Write([]byte{0x05, 0x02})
		// RFC 1929 subnegotiation: VER(1) ULEN(1) UNAME PLEN(1) PASSWD
		ver, err := br.ReadByte()
		if err != nil || ver != 0x01 {
			return
		}
		uLen, err := br.ReadByte()
		if err != nil {
			return
		}
		uBuf := make([]byte, uLen)
		if _, err := io.ReadFull(br, uBuf); err != nil {
			return
		}
		pLen, err := br.ReadByte()
		if err != nil {
			return
		}
		pBuf := make([]byte, pLen)
		if _, err := io.ReadFull(br, pBuf); err != nil {
			return
		}
		rawUser = string(uBuf)
		password = string(pBuf)
	} else if hasNoAuth {
		_, _ = conn.Write([]byte{0x05, 0x00})
	} else {
		_, _ = conn.Write([]byte{0x05, 0xFF})
		return
	}

	acc, creds, authErr := m.auth.Authenticate(clientIP, rawUser, password)
	if hasUserPass {
		if authErr != nil {
			_, _ = conn.Write([]byte{0x01, 0x01})
			m.recordLog(model.AccessLog{
				ClientIP: clientIP, AccountName: creds.BaseUsername, Protocol: "socks5",
				Status: "auth_failed", Error: authErr.Error(), DurationMs: time.Since(start).Milliseconds(),
			})
			return
		}
		_, _ = conn.Write([]byte{0x01, 0x00})
	} else if authErr != nil {
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, Protocol: "socks5",
			Status: "auth_failed", Error: authErr.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}

	// 2. Request: VER(1) CMD(1) RSV(1) ATYP(1) DST.ADDR DST.PORT(2)
	reqHdr := make([]byte, 4)
	if _, err := io.ReadFull(br, reqHdr); err != nil || reqHdr[0] != 0x05 {
		return
	}
	if reqHdr[1] != 0x01 { // Only TCP CONNECT
		_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var host string
	switch reqHdr[3] {
	case 0x01: // IPv4
		buf := make([]byte, 4)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		host = net.IP(buf).String()
	case 0x03: // Domain
		dLen, err := br.ReadByte()
		if err != nil {
			return
		}
		buf := make([]byte, dLen)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		host = string(buf)
	case 0x04: // IPv6
		buf := make([]byte, 16)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		host = net.IP(buf).String()
	default:
		_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(br, portBuf); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(portBuf)
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))

	// Guard check
	if blocked, reason := m.guard.Check(host); blocked {
		_, _ = conn.Write([]byte{0x05, 0x02, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: "socks5", Target: target,
			Status: "rejected", Error: reason, DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}

	// Concurrency check
	if !m.state.TryAcquireConn(acc.ID, acc.MaxConcurrency) {
		_, _ = conn.Write([]byte{0x05, 0x02, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: "socks5", Target: target,
			Status: "rejected", Error: ErrConcurrencyLimit.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}
	defer m.state.ReleaseConn(acc.ID)

	poolID := cfg.DefaultPoolID
	if poolID == 0 {
		poolID = acc.DefaultPoolID
	}
	region := creds.Region
	if region == "" {
		region = cfg.DefaultRegion
	}

	upstream, node, retries, err := m.dispatcher.DialWithRetry(context.Background(), DispatchRequest{
		AccountID:     acc.ID,
		PoolID:        poolID,
		Region:        region,
		SessionID:     creds.SessionID,
		StickyMinutes: creds.StickyMinutes,
		Strict:        creds.Strict,
		TargetHost:    host,
		TargetPort:    port,
	})
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		status := "dial_failed"
		if errors.Is(err, ErrNoAvailableNode) || errors.Is(err, ErrStrictStickyUnavailable) {
			status = "no_node"
		}
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: "socks5", Target: target,
			ReqRegion: region, SessionID: creds.SessionID, Retries: retries,
			Status: status, Error: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}
	defer upstream.Close()

	// Success reply
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	_ = conn.SetReadDeadline(time.Time{})

	targetRegion := m.lookupTargetRegion(host)
	m.state.IncLiveRequest()
	connID := m.state.RegisterActiveConn(store.ActiveConnInfo{
		Protocol:     "socks5",
		AccountName:  acc.Username,
		ClientIP:     clientIP,
		Target:       target,
		TargetHost:   strings.ToLower(host),
		TargetRegion: targetRegion,
		NodeID:       node.ID,
		NodeName:     node.Name,
		ExitRegion:   node.EffectiveRegion(),
		ExitIP:       node.ExitIP,
		StartedAt:    start,
	})
	defer m.state.UnregisterActiveConn(connID)

	tx, rx := relayBiDir(conn, br, upstream,
		func(n int64) {
			m.state.AddLiveTraffic(n, 0)
			m.state.UpdateActiveConnBytes(connID, n, 0)
		},
		func(n int64) {
			m.state.AddLiveTraffic(0, n)
			m.state.UpdateActiveConnBytes(connID, 0, n)
		},
	)
	m.state.AddAccountTraffic(acc.ID, tx+rx)
	m.state.AddNodeTraffic(node.ID, tx, rx)
	m.state.RecordHourlyTraffic(tx, rx)

	if latestReg := m.lookupTargetRegion(host); latestReg != "OTHER" {
		targetRegion = latestReg
	}
	m.recordLog(model.AccessLog{
		ClientIP: clientIP, AccountName: acc.Username, Protocol: "socks5", Target: target, TargetRegion: targetRegion,
		ReqRegion: region, SessionID: creds.SessionID,
		NodeID: node.ID, NodeName: node.Name, NodeRegion: node.EffectiveRegion(), ExitIP: node.ExitIP,
		Retries: retries, DurationMs: time.Since(start).Milliseconds(),
		TxBytes: tx, RxBytes: rx, Status: "ok",
	})
}

// --- HTTP & HTTPS (CONNECT) Handler ---

func (m *ListenerManager) handleHTTP(conn net.Conn, br *bufio.Reader, cfg model.ProxyListener) {
	start := time.Now()
	clientIP := clientHost(conn.RemoteAddr())

	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}

	proto := "http"
	if req.Method == http.MethodConnect {
		proto = "https"
	}

	rawUser, password := parseProxyAuthHeader(req.Header.Get("Proxy-Authorization"))
	acc, creds, authErr := m.auth.Authenticate(clientIP, rawUser, password)
	if authErr != nil {
		writeHTTPError(conn, http.StatusProxyAuthRequired, "Proxy Authentication Required", true)
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: creds.BaseUsername, Protocol: proto, Target: req.Host,
			Status: "auth_failed", Error: authErr.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}

	host, port, err := extractHTTPTarget(req)
	if err != nil {
		writeHTTPError(conn, http.StatusBadRequest, "Invalid Target Host", false)
		return
	}
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))

	if blocked, reason := m.guard.Check(host); blocked {
		writeHTTPError(conn, http.StatusForbidden, "Target Blocked: "+reason, false)
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: proto, Target: target,
			Status: "rejected", Error: reason, DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}

	if !m.state.TryAcquireConn(acc.ID, acc.MaxConcurrency) {
		writeHTTPError(conn, http.StatusTooManyRequests, "Max Concurrency Reached", false)
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: proto, Target: target,
			Status: "rejected", Error: ErrConcurrencyLimit.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}
	defer m.state.ReleaseConn(acc.ID)

	poolID := cfg.DefaultPoolID
	if poolID == 0 {
		poolID = acc.DefaultPoolID
	}
	region := creds.Region
	if region == "" {
		region = cfg.DefaultRegion
	}

	upstream, node, retries, err := m.dispatcher.DialWithRetry(context.Background(), DispatchRequest{
		AccountID:     acc.ID,
		PoolID:        poolID,
		Region:        region,
		SessionID:     creds.SessionID,
		StickyMinutes: creds.StickyMinutes,
		Strict:        creds.Strict,
		TargetHost:    host,
		TargetPort:    port,
	})
	if err != nil {
		code := http.StatusBadGateway
		status := "dial_failed"
		if errors.Is(err, ErrNoAvailableNode) || errors.Is(err, ErrStrictStickyUnavailable) {
			code = http.StatusServiceUnavailable
			status = "no_node"
		}
		writeHTTPError(conn, code, err.Error(), false)
		m.recordLog(model.AccessLog{
			ClientIP: clientIP, AccountName: acc.Username, Protocol: proto, Target: target,
			ReqRegion: region, SessionID: creds.SessionID, Retries: retries,
			Status: status, Error: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		return
	}
	defer upstream.Close()
	_ = conn.SetReadDeadline(time.Time{})

	targetRegion := m.lookupTargetRegion(host)
	m.state.IncLiveRequest()
	connID := m.state.RegisterActiveConn(store.ActiveConnInfo{
		Protocol:     proto,
		AccountName:  acc.Username,
		ClientIP:     clientIP,
		Target:       target,
		TargetHost:   strings.ToLower(host),
		TargetRegion: targetRegion,
		NodeID:       node.ID,
		NodeName:     node.Name,
		ExitRegion:   node.EffectiveRegion(),
		ExitIP:       node.ExitIP,
		StartedAt:    start,
	})
	defer m.state.UnregisterActiveConn(connID)

	onTx := func(n int64) {
		m.state.AddLiveTraffic(n, 0)
		m.state.UpdateActiveConnBytes(connID, n, 0)
	}
	onRx := func(n int64) {
		m.state.AddLiveTraffic(0, n)
		m.state.UpdateActiveConnBytes(connID, 0, n)
	}

	var tx, rx int64
	if req.Method == http.MethodConnect {
		_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		tx, rx = relayBiDir(conn, br, upstream, onTx, onRx)
	} else {
		// Clean hop-by-hop proxy headers and forward plain HTTP request
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("Proxy-Connection")
		req.RequestURI = ""
		if err := req.Write(upstream); err != nil {
			writeHTTPError(conn, http.StatusBadGateway, err.Error(), false)
			return
		}
		tx, rx = relayBiDir(conn, br, upstream, onTx, onRx)
	}

	m.state.AddAccountTraffic(acc.ID, tx+rx)
	m.state.AddNodeTraffic(node.ID, tx, rx)
	m.state.RecordHourlyTraffic(tx, rx)
	if latestReg := m.lookupTargetRegion(host); latestReg != "OTHER" {
		targetRegion = latestReg
	}
	m.recordLog(model.AccessLog{
		ClientIP: clientIP, AccountName: acc.Username, Protocol: proto, Target: target, TargetRegion: targetRegion,
		ReqRegion: region, SessionID: creds.SessionID,
		NodeID: node.ID, NodeName: node.Name, NodeRegion: node.EffectiveRegion(), ExitIP: node.ExitIP,
		Retries: retries, DurationMs: time.Since(start).Milliseconds(),
		TxBytes: tx, RxBytes: rx, Status: "ok",
	})
}

func (m *ListenerManager) lookupTargetRegion(host string) string {
	if m.geo == nil {
		return "OTHER"
	}
	return m.geo.LookupTarget(host)
}

func (m *ListenerManager) recordLog(entry model.AccessLog) {
	if m.state != nil {
		m.state.PushAccessLog(entry)
	}
}

func parseProxyAuthHeader(header string) (string, string) {
	if header == "" {
		return "", ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Basic") {
		return "", ""
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parts[1]))
	if err != nil {
		return "", ""
	}
	u, p, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return "", ""
	}
	return u, p
}

func extractHTTPTarget(req *http.Request) (string, uint16, error) {
	hostPort := req.Host
	if hostPort == "" && req.URL != nil {
		hostPort = req.URL.Host
	}
	if hostPort == "" {
		return "", 0, errors.New("missing host")
	}
	if h, pStr, err := net.SplitHostPort(hostPort); err == nil {
		p, err := strconv.ParseUint(pStr, 10, 16)
		if err != nil {
			return "", 0, err
		}
		return h, uint16(p), nil
	}
	if req.Method == http.MethodConnect || (req.URL != nil && strings.EqualFold(req.URL.Scheme, "https")) {
		return hostPort, 443, nil
	}
	return hostPort, 80, nil
}

func writeHTTPError(conn net.Conn, status int, msg string, authChallenge bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
	if authChallenge {
		b.WriteString("Proxy-Authenticate: Basic realm=\"clash2proxy\"\r\n")
	}
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	fmt.Fprintf(&b, "Content-Length: %d\r\n", len(msg))
	b.WriteString("Connection: close\r\n\r\n")
	b.WriteString(msg)
	_, _ = io.WriteString(conn, b.String())
}

var relayBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32*1024)
		return &b
	},
}

type byteCounterReader struct {
	r       io.Reader
	onBytes func(int64)
}

func (b *byteCounterReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if n > 0 && b.onBytes != nil {
		b.onBytes(int64(n))
	}
	return n, err
}

func relayBiDir(client net.Conn, clientReader io.Reader, upstream net.Conn, onTx, onRx func(int64)) (tx int64, rx int64) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		bufPtr := relayBufPool.Get().(*[]byte)
		defer relayBufPool.Put(bufPtr)
		tx, _ = io.CopyBuffer(upstream, &byteCounterReader{r: clientReader, onBytes: onTx}, *bufPtr)
		if tc, ok := upstream.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		bufPtr := relayBufPool.Get().(*[]byte)
		defer relayBufPool.Put(bufPtr)
		rx, _ = io.CopyBuffer(client, &byteCounterReader{r: upstream, onBytes: onRx}, *bufPtr)
		if tc, ok := client.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
	return tx, rx
}
