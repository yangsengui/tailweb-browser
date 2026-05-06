package main

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>

static char* tailweb_jstring_to_c(JNIEnv* env, jstring s) {
    if (s == NULL) {
        return NULL;
    }
    const char* utf = (*env)->GetStringUTFChars(env, s, 0);
    if (utf == NULL) {
        return NULL;
    }
    char* copy = strdup(utf);
    (*env)->ReleaseStringUTFChars(env, s, utf);
    return copy;
}

static jstring tailweb_c_to_jstring(JNIEnv* env, const char* s) {
    if (s == NULL) {
        s = "";
    }
    return (*env)->NewStringUTF(env, s);
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"tailscale.com/tsnet"
)

var tailweb appBackend

var (
	tailscale4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscale6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

type appBackend struct {
	mu sync.Mutex

	ts         *tsnet.Server
	initDone   bool
	proxy      *http.Server
	proxyLn    net.Listener
	proxyPort  int
	transport  *http.Transport
	authURL    string
	lastLog    string
	lastError  string
	startedAt  time.Time
	hostname   string
	stateDir   string
	controlURL string
}

type statusJSON struct {
	Started        bool     `json:"started"`
	Running        bool     `json:"running"`
	BackendState   string   `json:"backendState"`
	ProxyPort      int      `json:"proxyPort"`
	AuthURL        string   `json:"authUrl"`
	TailscaleIPs   []string `json:"tailscaleIps"`
	MagicDNSSuffix string   `json:"magicDnsSuffix"`
	Hostname       string   `json:"hostname"`
	StateDir       string   `json:"stateDir"`
	ControlURL     string   `json:"controlUrl"`
	LastLog        string   `json:"lastLog"`
	LastError      string   `json:"lastError"`
	UptimeSeconds  int64    `json:"uptimeSeconds"`
	Health         []string `json:"health"`
}

//export Java_com_codeup_tailweb_TailBackend_startNative
func Java_com_codeup_tailweb_TailBackend_startNative(env *C.JNIEnv, class C.jclass, stateDir C.jstring, hostname C.jstring, authKey C.jstring, controlURL C.jstring) C.jint {
	return C.jint(tailweb.start(jString(env, stateDir), jString(env, hostname), jString(env, authKey), jString(env, controlURL)))
}

//export Java_com_codeup_tailweb_TailBackend_stopNative
func Java_com_codeup_tailweb_TailBackend_stopNative(env *C.JNIEnv, class C.jclass) {
	tailweb.stop()
}

//export Java_com_codeup_tailweb_TailBackend_statusJsonNative
func Java_com_codeup_tailweb_TailBackend_statusJsonNative(env *C.JNIEnv, class C.jclass) C.jstring {
	s := C.CString(tailweb.status())
	defer C.free(unsafe.Pointer(s))
	return C.tailweb_c_to_jstring(env, s)
}

func main() {}

func jString(env *C.JNIEnv, value C.jstring) string {
	c := C.tailweb_jstring_to_c(env, value)
	if c == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

func (b *appBackend) start(stateDir, hostname, authKey, controlURL string) int {
	stateDir = strings.TrimSpace(stateDir)
	hostname = strings.TrimSpace(hostname)
	authKey = strings.TrimSpace(authKey)
	controlURL = strings.TrimSpace(controlURL)

	if stateDir == "" {
		b.setError("missing app state directory")
		return 2
	}
	if hostname == "" {
		hostname = "tailweb-android"
	}
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		b.setError("create state directory: " + err.Error())
		return 3
	}

	b.mu.Lock()
	if b.ts != nil {
		b.mu.Unlock()
		return 0
	}

	b.initDone = false
	b.authURL = ""
	b.lastError = ""
	b.lastLog = "starting tailscale userspace backend"
	b.startedAt = time.Now()
	b.hostname = hostname
	b.stateDir = stateDir
	b.controlURL = controlURL

	ts := &tsnet.Server{
		Dir:        stateDir,
		Hostname:   hostname,
		AuthKey:    authKey,
		ControlURL: controlURL,
		UserLogf:   b.userLogf,
	}
	b.ts = ts
	b.transport = &http.Transport{
		Proxy:                 nil,
		DialContext:           b.dialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}

	if err := b.startProxyLocked(); err != nil {
		b.ts = nil
		b.transport = nil
		b.lastError = "start local proxy: " + err.Error()
		b.mu.Unlock()
		return 4
	}
	b.mu.Unlock()

	go func() {
		if err := ts.Start(); err != nil {
			b.setError("tailscale start: " + err.Error())
		}
		b.mu.Lock()
		if b.ts == ts {
			b.initDone = true
		}
		b.mu.Unlock()
	}()

	return 0
}

func (b *appBackend) stop() {
	b.mu.Lock()
	ts := b.ts
	proxy := b.proxy
	proxyLn := b.proxyLn
	transport := b.transport

	b.ts = nil
	b.initDone = false
	b.proxy = nil
	b.proxyLn = nil
	b.proxyPort = 0
	b.transport = nil
	b.authURL = ""
	b.lastLog = "stopped"
	b.mu.Unlock()

	if transport != nil {
		transport.CloseIdleConnections()
	}
	if proxy != nil {
		_ = proxy.Close()
	}
	if proxyLn != nil {
		_ = proxyLn.Close()
	}
	if ts != nil {
		_ = ts.Close()
	}
}

func (b *appBackend) status() string {
	b.mu.Lock()
	ts := b.ts
	initDone := b.initDone
	out := statusJSON{
		Started:       ts != nil,
		BackendState:  "Stopped",
		ProxyPort:     b.proxyPort,
		AuthURL:       b.authURL,
		Hostname:      b.hostname,
		StateDir:      b.stateDir,
		ControlURL:    b.controlURL,
		LastLog:       b.lastLog,
		LastError:     b.lastError,
		UptimeSeconds: int64(time.Since(b.startedAt).Seconds()),
	}
	if ts != nil && !b.startedAt.IsZero() {
		out.BackendState = "Starting"
	}
	b.mu.Unlock()

	if ts != nil && initDone {
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		lc, err := ts.LocalClient()
		if err == nil {
			st, err := lc.Status(ctx)
			if err == nil {
				out.BackendState = st.BackendState
				out.Running = st.BackendState == "Running"
				if st.AuthURL != "" {
					out.AuthURL = st.AuthURL
				}
				out.Health = append(out.Health, st.Health...)
				if st.MagicDNSSuffix != "" {
					out.MagicDNSSuffix = st.MagicDNSSuffix
				}
				if st.CurrentTailnet != nil && st.CurrentTailnet.MagicDNSSuffix != "" {
					out.MagicDNSSuffix = st.CurrentTailnet.MagicDNSSuffix
				}
				for _, ip := range st.TailscaleIPs {
					out.TailscaleIPs = append(out.TailscaleIPs, ip.String())
				}
			} else if out.LastError == "" {
				out.LastError = "tailscale status: " + err.Error()
			}
		} else if out.LastError == "" {
			out.LastError = "tailscale local client: " + err.Error()
		}
		cancel()
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return `{"lastError":"marshal status failed"}`
	}
	return string(raw)
}

func (b *appBackend) startProxyLocked() error {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           http.HandlerFunc(b.handleProxy),
		ReadHeaderTimeout: 15 * time.Second,
	}
	b.proxy = srv
	b.proxyLn = ln
	b.proxyPort = ln.Addr().(*net.TCPAddr).Port

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			b.setError("proxy serve: " + err.Error())
		}
	}()
	return nil
}

func (b *appBackend) handleProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		b.handleConnect(w, r)
		return
	}
	if isUpgradeRequest(r) {
		b.handleUpgrade(w, r)
		return
	}
	b.handleHTTP(w, r)
}

func (b *appBackend) handleConnect(w http.ResponseWriter, r *http.Request) {
	target := withDefaultPort(r.Host, "443")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	upstream, err := b.dialContext(ctx, "tcp", target)
	cancel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "proxy hijacking unsupported", http.StatusInternalServerError)
		return
	}
	client, _, err := hijacker.Hijack()
	if err != nil {
		upstream.Close()
		return
	}

	if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		client.Close()
		upstream.Close()
		return
	}
	tunnel(client, upstream)
}

func (b *appBackend) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	target := withDefaultPort(r.Host, defaultPort(r.URL.Scheme))
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	upstream, err := b.dialContext(ctx, "tcp", target)
	cancel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "proxy hijacking unsupported", http.StatusInternalServerError)
		return
	}
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		upstream.Close()
		return
	}

	out := cloneRequest(r)
	out.Header.Del("Proxy-Connection")
	if err := out.Write(upstream); err != nil {
		client.Close()
		upstream.Close()
		return
	}
	if buffered.Reader.Buffered() > 0 {
		_, _ = io.CopyN(upstream, buffered, int64(buffered.Reader.Buffered()))
	}
	tunnel(client, upstream)
}

func (b *appBackend) handleHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	transport := b.transport
	b.mu.Unlock()
	if transport == nil {
		http.Error(w, "proxy is not running", http.StatusServiceUnavailable)
		return
	}

	out := cloneRequest(r)
	removeHopHeaders(out.Header)

	resp, err := transport.RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	removeHopHeaders(resp.Header)
	copyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (b *appBackend) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if shouldUseTailnet(address) {
		b.mu.Lock()
		ts := b.ts
		b.mu.Unlock()
		if ts == nil {
			return nil, errors.New("tailscale backend is not running")
		}
		return ts.Dial(ctx, network, address)
	}
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func cloneRequest(r *http.Request) *http.Request {
	out := new(http.Request)
	*out = *r
	out.RequestURI = ""
	out.Header = r.Header.Clone()
	if out.URL.Scheme == "" {
		out.URL.Scheme = "http"
	}
	if out.URL.Host == "" {
		out.URL.Host = r.Host
	}
	out.Host = out.URL.Host
	return out
}

func shouldUseTailnet(address string) bool {
	host := hostOnly(address)
	if host == "" {
		return false
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" {
		return false
	}
	if ip, err := netip.ParseAddr(lower); err == nil {
		return tailscale4.Contains(ip) || tailscale6.Contains(ip)
	}
	if strings.HasSuffix(lower, ".ts.net") || strings.HasSuffix(lower, ".tailscale") {
		return true
	}
	return !strings.Contains(lower, ".")
}

func hostOnly(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(address, "[]")
}

func withDefaultPort(hostport, port string) string {
	if _, _, err := net.SplitHostPort(hostport); err == nil {
		return hostport
	}
	host := strings.Trim(hostport, "[]")
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

func defaultPort(scheme string) string {
	switch strings.ToLower(scheme) {
	case "https", "wss":
		return "443"
	default:
		return "80"
	}
}

func isUpgradeRequest(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || headerContainsToken(r.Header.Get("Connection"), "upgrade")
}

func headerContainsToken(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func removeHopHeaders(h http.Header) {
	for _, f := range strings.Split(h.Get("Connection"), ",") {
		if f = strings.TrimSpace(f); f != "" {
			h.Del(f)
		}
	}
	for _, k := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(k)
	}
}

func copyHeader(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

func tunnel(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(a, b)
		closeWrite(a)
		_ = b.Close()
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(b, a)
		closeWrite(b)
		_ = a.Close()
	}()
	wg.Wait()
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}

func (b *appBackend) userLogf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	b.mu.Lock()
	b.lastLog = msg
	if authURL := extractAuthURL(msg); authURL != "" {
		b.authURL = authURL
	}
	b.mu.Unlock()
}

func (b *appBackend) setError(msg string) {
	b.mu.Lock()
	b.lastError = msg
	b.lastLog = msg
	b.mu.Unlock()
}

func extractAuthURL(msg string) string {
	for _, field := range strings.Fields(msg) {
		field = strings.TrimRight(field, ".,;)\"]}")
		if strings.HasPrefix(field, "https://login.tailscale.com/") {
			return field
		}
	}
	return ""
}
