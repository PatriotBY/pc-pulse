package main

import (
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web
var webFS embed.FS

const (
	historyLen = 61
	maxClients = 16
)

// Hub keeps the last minute of readings and hands new ones to every phone.
type Hub struct {
	mu      sync.Mutex
	key     string
	port    int
	history [][]byte
	clients map[chan []byte]bool
}

func newHub(key string, port int) *Hub {
	return &Hub{key: key, port: port, clients: map[chan []byte]bool{}}
}

func (h *Hub) publish(s Snapshot) {
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = append(h.history, b)
	if len(h.history) > historyLen {
		h.history = h.history[1:]
	}
	for c := range h.clients {
		select {
		case c <- b:
		default: // a stalled phone must not hold up the others
		}
	}
}

func (h *Hub) subscribe() (c chan []byte, history []byte, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) >= maxClients {
		return nil, nil, false
	}
	c = make(chan []byte, 8)
	h.clients[c] = true
	raw := make([]json.RawMessage, len(h.history))
	for i, b := range h.history {
		raw[i] = b
	}
	history, _ = json.Marshal(raw)
	return c, history, true
}

func (h *Hub) unsubscribe(c chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
}

// setKey replaces the secret and disconnects everybody who used the old one.
func (h *Hub) setKey(k string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.key = k
	for c := range h.clients {
		close(c)
		delete(h.clients, c)
	}
}

func (h *Hub) currentKey() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.key
}

func (h *Hub) run(c Collector) {
	next := time.Now()
	for {
		h.publish(c.Collect())
		next = next.Add(time.Second)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else {
			next = time.Now() // after sleep or a slow reading: do not catch up
		}
	}
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10") // Tailscale and similar VPNs

// isLocal accepts home-network, VPN and loopback addresses only, so that a
// forwarded router port does not expose the readings to the internet.
func isLocal(remote string) bool {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	a := ap.Addr().Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || cgnat.Contains(a)
}

func (h *Hub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /pair", h.pair)
	mux.HandleFunc("GET /k/{key}/{file...}", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("key")), []byte(h.currentKey())) != 1 {
			denied(w)
			return
		}
		switch f := r.PathValue("file"); f {
		case "events":
			h.events(w, r)
		case "":
			http.ServeFileFS(w, r, webFS, "web/app.html")
		case "app.js", "app.css", "icon.png":
			http.ServeFileFS(w, r, webFS, "web/"+f)
		default:
			denied(w)
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { denied(w) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r.RemoteAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func denied(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprint(w, `<!doctype html><html lang="ru"><meta name="viewport" content="width=device-width"><title>PC Pulse</title><h1>Ссылка не подходит</h1><p>Щёлкните значок PC Pulse на компьютере и отсканируйте QR-код ещё раз.</p>`)
}

func (h *Hub) events(w http.ResponseWriter, r *http.Request) {
	c, history, ok := h.subscribe()
	if !ok {
		http.Error(w, "too many clients", http.StatusServiceUnavailable)
		return
	}
	defer h.unsubscribe(c)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(event string, b []byte) bool {
		rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		return err == nil && rc.Flush() == nil
	}
	if !send("history", history) {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case b, open := <-c:
			if !open || !send("tick", b) {
				return
			}
		}
	}
}

type address struct {
	Label, URL string
	QR         template.URL
}

func lanAddresses() []string {
	first := ""
	// Connecting a UDP socket sends nothing; it only asks which local address
	// Windows would use to reach the outside.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		first = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	var out []string
	if isLocal(first + ":1") {
		out = append(out, first)
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() {
			continue
		}
		if s := n.IP.String(); s != first && isLocal(s+":1") {
			out = append(out, s)
		}
	}
	return out
}

var pairTmpl = template.Must(template.ParseFS(webFS, "web/pair.html"))

// pair shows the QR code. It reveals the secret, so it answers only on this
// computer, and only under a loopback name (which stops DNS rebinding).
func (h *Hub) pair(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.Host)
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !ap.Addr().Unmap().IsLoopback() || (host != "127.0.0.1" && host != "localhost") {
		denied(w)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	mk := func(label, host string) address {
		u := fmt.Sprintf("http://%s:%d/k/%s/", host, h.port, h.currentKey())
		a := address{Label: label, URL: u}
		if png, err := qrcode.Encode(u, qrcode.Medium, 640); err == nil {
			a.QR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
		}
		return a
	}
	var list []address
	for _, ip := range lanAddresses() {
		list = append(list, mk("Адрес "+ip, ip))
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		n := strings.ToLower(name) + ".local"
		list = append(list, mk("Имя "+n, n))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	pairTmpl.Execute(w, list)
}

// listen uses the saved port. On the very first start it may move on to a
// free one; later the port must stay, because phones have it in their link.
func listen(c *Config, firstRun bool) (net.Listener, error) {
	tries := 1
	if firstRun {
		tries = 20
	}
	var err error
	for i := range tries {
		var l net.Listener
		if l, err = net.Listen("tcp4", fmt.Sprintf(":%d", c.Port+i)); err == nil {
			c.Port += i
			return l, nil
		}
	}
	return nil, err
}

func serve(l net.Listener, h *Hub) error {
	s := &http.Server{Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	return s.Serve(l)
}
