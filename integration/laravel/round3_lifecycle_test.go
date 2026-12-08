//go:build braindev

package brainlaravel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
)

func TestRound3StressWorkParticipatesInApplicationShutdown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	defer unblock()
	app, err := laravel.New(options(t, "local", "http://127.0.0.1:8000"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	body := fmt.Sprintf(`{"method":"GET","url":%q,"count":1,"concurrency":1,"timeout":5}`, target.URL)
	req := httptest.NewRequest("POST", "http://127.0.0.1:8000/_laravel-brain/api/stress-test", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Origin", "http://127.0.0.1:8000")
	req.Header.Set("Content-Type", "application/json")
	requestContext, endRequest := context.WithCancel(context.Background())
	defer endRequest()
	req = req.WithContext(requestContext)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("start stress: %d %s", w.Code, w.Body.String())
	}
	var startedJob struct {
		JobID string `json:"jobId"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &startedJob); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stress request never started")
	}
	endRequest()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := app.WaitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("framework shutdown ignored in-flight Brain stress work: %v", err)
	}
	unblock()
	finished, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := app.WaitBackground(finished); err != nil {
		t.Fatalf("completed stress work stayed registered: %v", err)
	}
	statusRequest := httptest.NewRequest("GET", "http://127.0.0.1:8000/_laravel-brain/api/stress-test/"+startedJob.JobID, nil)
	statusRequest.RemoteAddr = "127.0.0.1:1234"
	status := httptest.NewRecorder()
	app.ServeHTTP(status, statusRequest)
	var job struct {
		Status string
		Result struct{ Succeeded int }
	}
	if err := json.Unmarshal(status.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if status.Code != 200 || job.Status != "done" || job.Result.Succeeded != 1 {
		t.Fatalf("request cancellation interrupted tracked stress job: %d %s", status.Code, status.Body.String())
	}
}
