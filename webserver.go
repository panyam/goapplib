package goapplib

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
)

// WebAppServer provides a generic HTTP server with optional CORS and logging.
//
// An app already on servicekit should use its http.ListenAndServeGraceful instead. It has the same
// shutdown hook and drain timeout, plus signal handling, TLS and a bound listener. goapplib keeps
// WebAppServer for apps that don't depend on servicekit.
type WebAppServer struct {
	Address     string
	GrpcAddress string

	// AllowLocalDev prints a banner with clickable local and LAN links at startup. It no longer
	// turns on CORS: set AllowedOrigins to []string{"*"} for that.
	AllowLocalDev bool

	// AllowedOrigins turns on CORS for these origins (see CORSOrigins). Empty sends no CORS
	// headers.
	AllowedOrigins []string

	// RequestLog, when set, gets one Info record per request with its method, path, status
	// and duration. Nil logs nothing.
	RequestLog *slog.Logger

	// OnShutdown runs when stopChan fires, before the server stops taking requests, so open
	// connections can still be told to reconnect (a WebSocket router's Drain, say). The server
	// shuts down once it returns. Its ctx carries ShutdownTimeout.
	OnShutdown func(ctx context.Context)

	// ShutdownTimeout bounds OnShutdown and the drain of in-flight requests together. Zero
	// waits for both without a limit.
	ShutdownTimeout time.Duration
}

// StartWithHandler serves handler on s.Address until stopChan fires. It sends one value on
// srvErr and returns the same value. After a stop, the value comes once in-flight requests have
// finished: http.ErrServerClosed for a clean drain, or the error that cut it short. Otherwise it
// is the error that stopped ListenAndServe, such as the address being in use.
func (s *WebAppServer) StartWithHandler(ctx context.Context, handler http.Handler, srvErr chan error, stopChan chan bool) error {
	if s.AllowLocalDev {
		PrintStartupMessage(s.Address)
	} else {
		log.Println("Starting http web server on: ", s.Address)
	}
	if len(s.AllowedOrigins) > 0 {
		handler = CORSOrigins(s.AllowedOrigins, handler)
	}
	if s.RequestLog != nil {
		handler = withLogger(handler, s.RequestLog)
	}
	server := &http.Server{
		Addr:        s.Address,
		BaseContext: func(_ net.Listener) context.Context { return ctx },
		Handler:     handler,
	}

	drained := make(chan error, 1)
	go func() {
		<-stopChan
		ctx := context.Background()
		if s.ShutdownTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, s.ShutdownTimeout)
			defer cancel()
		}
		if s.OnShutdown != nil {
			s.OnShutdown(ctx)
		}
		drained <- server.Shutdown(ctx)
	}()
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		if derr := <-drained; derr != nil {
			err = derr
		}
	}
	srvErr <- err
	return err
}

func withLogger(handler http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := httpsnoop.CaptureMetrics(handler, w, r)
		logger.LogAttrs(r.Context(), slog.LevelInfo, "http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", m.Code),
			slog.Duration("duration", m.Duration))
	})
}

// CORS allows every origin, without credentials. It is CORSOrigins with "*".
func CORS(next http.Handler) http.Handler {
	return CORSOrigins([]string{"*"}, next)
}

// CORSOrigins adds CORS headers for requests whose Origin is in origins, and answers their
// OPTIONS preflights with 204. A listed origin is echoed back with Allow-Credentials, so cookies
// and Authorization work from it. "*" in origins allows any origin without credentials, since
// browsers reject a credentialed response to "*". A request from an unlisted origin, or with no
// Origin, gets no CORS headers and goes to next unchanged.
func CORSOrigins(origins []string, next http.Handler) http.Handler {
	anyOrigin := false
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		if o == "*" {
			anyOrigin = true
		}
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		h := w.Header()
		h.Add("Vary", "Origin")
		switch {
		case origin == "":
			next.ServeHTTP(w, r)
			return
		case allowed[origin]:
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
		case anyOrigin:
			h.Set("Access-Control-Allow-Origin", "*")
		default:
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, Origin, Cache-Control, X-Requested-With")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ANSI color codes
const (
	ColorReset  = "\033[0m"
	ColorCyan   = "\033[36m"
	ColorGreen  = "\033[32m"
	ColorYellow = "\033[33m"
	ColorBold   = "\033[1m"
)

// makeClickableLink creates a clickable terminal link using OSC 8 escape sequences
func makeClickableLink(url string, color string) string {
	return fmt.Sprintf("\033]8;;%s\033\\%s%s%s\033]8;;\033\\", url, color, url, ColorReset)
}

// GetLocalIP returns the local network IP address (preferring ethernet/wifi over localhost)
func GetLocalIP() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}

	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipnet.IP.To4() != nil {
				return ipnet.IP.String(), nil
			}
		}
	}

	return "", fmt.Errorf("no local network IP found")
}

// PrintStartupMessage prints a colorized startup message with clickable links
func PrintStartupMessage(address string) {
	port := address
	if strings.HasPrefix(port, ":") {
		port = port[1:]
	} else {
		parts := strings.Split(address, ":")
		if len(parts) > 0 {
			port = parts[len(parts)-1]
		}
	}

	fmt.Println()
	fmt.Printf("%s%s╔════════════════════════════════════════════════════════════╗%s\n", ColorBold, ColorCyan, ColorReset)
	fmt.Printf("%s%s║  Server started! Open in your browser:                     ║%s\n", ColorBold, ColorCyan, ColorReset)
	fmt.Printf("%s%s╠════════════════════════════════════════════════════════════╣%s\n", ColorBold, ColorCyan, ColorReset)

	localhostURL := fmt.Sprintf("http://localhost:%s", port)
	clickableLocalhost := makeClickableLink(localhostURL, ColorGreen)
	spaces := max(0, 60-len(localhostURL)) - 2
	fmt.Printf("%s%s║  %s%s%s%s║%s\n",
		ColorBold, ColorCyan, clickableLocalhost, ColorCyan, ColorBold, strings.Repeat(" ", spaces), ColorReset)

	if localIP, err := GetLocalIP(); err == nil {
		networkURL := fmt.Sprintf("http://%s:%s", localIP, port)
		clickableNetwork := makeClickableLink(networkURL, ColorYellow)
		spaces := max(0, 60-len(networkURL)) - 2
		fmt.Printf("%s%s║  %s%s%s%s║%s\n",
			ColorBold, ColorCyan, clickableNetwork, ColorCyan, ColorBold, strings.Repeat(" ", spaces), ColorReset)
	}

	fmt.Printf("%s%s╚════════════════════════════════════════════════════════════╝%s\n", ColorBold, ColorCyan, ColorReset)
	fmt.Println()
}
