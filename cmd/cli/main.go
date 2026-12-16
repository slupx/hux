package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
	"github.com/slupx/hux/internal/stream"
)

const (
	defaultServerURL = "http://localhost:8080"
	defaultAdminUser = "admin"
	requestTimeout   = 15 * time.Second
	maxResponseBytes = 64 << 10
)

var hopByHopHeaders = map[string]struct{}{
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailers":            {},
	"transfer-encoding":   {},
	"upgrade":             {},
	"host":                {},
	"content-length":      {},
}

func main() {
	_ = godotenv.Load()

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "replay":
		err = runReplay(ctx, os.Args[2:])
	case "listen":
		err = runListen(ctx, os.Args[2:])
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  hux replay --event <event_id> --to <target_url> [--server <url>] [--user <user>] [--password <pass>]")
	fmt.Fprintln(os.Stderr, "  hux listen --pipe <pipe_id> --to <target_url> [--server <url>] [--user <user>] [--password <pass>]")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Environment defaults: HUX_SERVER_URL, HUX_ADMIN_USER, HUX_ADMIN_PASSWORD")
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func runReplay(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	eventID := fs.String("event", "", "event ID to replay")
	toURL := fs.String("to", "", "destination URL to forward the webhook to")
	serverURL := fs.String("server", envOrDefault("HUX_SERVER_URL", defaultServerURL), "hux server base URL")
	user := fs.String("user", envOrDefault("HUX_ADMIN_USER", defaultAdminUser), "admin username")
	password := fs.String("password", os.Getenv("HUX_ADMIN_PASSWORD"), "admin password")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*eventID) == "" || strings.TrimSpace(*toURL) == "" {
		return errors.New("both --event and --to are required")
	}
	if err := validateHTTPURL(*toURL); err != nil {
		return fmt.Errorf("invalid --to URL: %w", err)
	}

	base := strings.TrimRight(strings.TrimSpace(*serverURL), "/")
	endpoint := fmt.Sprintf("%s/api/v1/events/%s", base, url.PathEscape(strings.TrimSpace(*eventID)))

	client := &http.Client{Timeout: requestTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if *password != "" {
		req.SetBasicAuth(*user, *password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch event: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var ev stream.StreamEvent
	if err := json.NewDecoder(resp.Body).Decode(&ev); err != nil {
		return fmt.Errorf("decode event: %w", err)
	}

	status, elapsed, err := forwardEvent(ctx, client, ev, *toURL)
	if err != nil {
		return fmt.Errorf("forward event %s: %w", ev.ID, err)
	}

	fmt.Printf("replayed %s event=%s → %d (%dms)\n", ev.Method, ev.ID, status, elapsed.Milliseconds())
	return nil
}

func runListen(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("listen", flag.ExitOnError)
	pipeID := fs.String("pipe", "", "pipe ID to subscribe to")
	toURL := fs.String("to", "", "destination URL to forward live webhooks to")
	serverURL := fs.String("server", envOrDefault("HUX_SERVER_URL", defaultServerURL), "hux server base URL")
	user := fs.String("user", envOrDefault("HUX_ADMIN_USER", defaultAdminUser), "admin username")
	password := fs.String("password", os.Getenv("HUX_ADMIN_PASSWORD"), "admin password")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*pipeID) == "" || strings.TrimSpace(*toURL) == "" {
		return errors.New("both --pipe and --to are required")
	}
	if err := validateHTTPURL(*toURL); err != nil {
		return fmt.Errorf("invalid --to URL: %w", err)
	}

	wsURL, err := buildStreamWSURL(*serverURL, strings.TrimSpace(*pipeID))
	if err != nil {
		return err
	}

	headers := http.Header{}
	if *password != "" {
		token := base64.StdEncoding.EncodeToString([]byte(*user + ":" + *password))
		headers.Set("Authorization", "Basic "+token)
	}

	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			return fmt.Errorf("connect websocket (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return fmt.Errorf("connect websocket: %w", err)
	}
	defer conn.Close()

	fmt.Printf("listening on pipe %s → forwarding to %s (Ctrl+C to stop)\n", *pipeID, *toURL)

	go func() {
		<-ctx.Done()
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(2*time.Second),
		)
		_ = conn.Close()
	}()

	client := &http.Client{Timeout: requestTimeout}
	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				fmt.Println("disconnected.")
				return nil
			}
			return fmt.Errorf("stream closed: %w", err)
		}

		var ev stream.StreamEvent
		if err := json.Unmarshal(msg, &ev); err != nil {
			fmt.Fprintf(os.Stderr, "failed to decode event: %v\n", err)
			continue
		}

		wg.Add(1)
		go func(event stream.StreamEvent) {
			defer wg.Done()
			fwdCtx, cancel := context.WithTimeout(ctx, requestTimeout)
			defer cancel()

			status, elapsed, fwdErr := forwardEvent(fwdCtx, client, event, *toURL)
			if fwdErr != nil {
				fmt.Fprintf(os.Stderr, "← %s event=%s → ERR (%dms): %v\n", event.Method, event.ID, elapsed.Milliseconds(), fwdErr)
				return
			}
			fmt.Printf("← %s event=%s → %d (%dms)\n", event.Method, event.ID, status, elapsed.Milliseconds())
		}(ev)
	}
}

func forwardEvent(ctx context.Context, client *http.Client, ev stream.StreamEvent, targetURL string) (int, time.Duration, error) {
	method := ev.Method
	if method == "" {
		method = http.MethodPost
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(ev.RawBody))
	if err != nil {
		return 0, 0, err
	}

	for k, vals := range ev.Headers {
		if _, skip := hopByHopHeaders[strings.ToLower(k)]; skip {
			continue
		}
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return 0, elapsed, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))

	return resp.StatusCode, elapsed, nil
}

func buildStreamWSURL(serverURL, pipeID string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(serverURL), "/"))
	if err != nil || parsed.Host == "" {
		return "", errors.New("invalid --server URL")
	}
	switch parsed.Scheme {
	case "http":
		parsed.Scheme = "ws"
	case "https":
		parsed.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported server scheme %q", parsed.Scheme)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/v1/pipes/" + url.PathEscape(pipeID) + "/stream"
	return parsed.String(), nil
}

func validateHTTPURL(raw string) error {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("must be a valid http:// or https:// URL")
	}
	return nil
}
