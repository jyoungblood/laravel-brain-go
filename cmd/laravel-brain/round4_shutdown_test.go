package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type round4AddressWriter struct{ address chan string }

func (w round4AddressWriter) Write(data []byte) (int, error) {
	w.address <- strings.TrimSpace(strings.TrimPrefix(string(data), "Open "))
	return len(data), nil
}

type round4BlockedServer struct {
	cancel     context.CancelFunc
	done       <-chan error
	connection net.Conn
	reader     *bufio.Reader
}

func round4StartBlockedServer(t *testing.T) round4BlockedServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	root := cliProject(t)
	address := make(chan string, 1)
	done := make(chan error, 1)
	var stderr bytes.Buffer
	go func() {
		done <- run(ctx, []string{"serve", "--project", root, "--port", "0"}, strings.NewReader(""), round4AddressWriter{address}, &stderr)
	}()
	var raw string
	select {
	case raw = <-address:
	case err := <-done:
		t.Fatalf("serve failed: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("serve didn't start")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	_ = connection.SetDeadline(time.Now().Add(8 * time.Second))
	_, err = fmt.Fprintf(connection, "POST /_laravel-brain/api/scan HTTP/1.1\r\nHost: %s\r\nOrigin: http://%s\r\nContent-Type: application/json\r\nContent-Length: 2\r\nExpect: 100-continue\r\nConnection: close\r\n\r\n", parsed.Host, parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(connection)
	response, err := http.ReadResponse(reader, &http.Request{Method: "POST"})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusContinue {
		t.Fatalf("body reader didn't start: %s", response.Status)
	}
	response.Body.Close()
	return round4BlockedServer{cancel: cancel, done: done, connection: connection, reader: reader}
}

func TestRound4ServeWaitsForActiveRequestDuringShutdown(t *testing.T) {
	server := round4StartBlockedServer(t)
	server.cancel()
	returned := false
	select {
	case err := <-server.done:
		returned = true
		t.Errorf("serve returned before its active request finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := server.connection.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(server.reader, &http.Request{Method: "POST"})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("active request failed during graceful shutdown: %s", response.Status)
	}
	if !returned {
		select {
		case err := <-server.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("serve didn't finish after request drained")
		}
	}
}

func TestRound4ServeClosesRequestsAfterShutdownDeadline(t *testing.T) {
	server := round4StartBlockedServer(t)
	server.cancel()
	select {
	case err := <-server.done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("shutdown did not report expired grace period: %v", err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("shutdown exceeded its grace period")
	}
	_, err := http.ReadResponse(server.reader, &http.Request{Method: "POST"})
	if err == nil {
		t.Fatal("incomplete request unexpectedly succeeded")
	}
	if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("expired shutdown left connection open")
	}
}
