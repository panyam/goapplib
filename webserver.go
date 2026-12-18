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
type WebAppServer struct {
	Address       string
	GrpcAddress   string
	AllowLocalDev bool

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
	if s.RequestLog != nil {
		handler = withLogger(handler, s.RequestLog)
	}
	if s.AllowLocalDev {
		handler = CORS(handler)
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

// CORS adds CORS headers for local development.
func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, Origin, Cache-Control, X-Requested-With")
		w.Header().Set("Access-Control-Allow-Methods", "PUT, DELETE")

		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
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
