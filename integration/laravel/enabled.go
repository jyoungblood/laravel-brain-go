//go:build braindev

package brainlaravel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"github.com/jyoungblood/laravel-brain-go/transport"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// Register installs the viewer only for explicitly local or testing applications.
// Both the configured URL and the connecting peer must be loopback addresses.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := app.Config()
	if cfg.App.Env != config.Local && cfg.App.Env != config.Testing {
		return fmt.Errorf("Brain is development-only: environment %q is not local or testing", cfg.App.Env)
	}
	u, err := url.Parse(cfg.App.URL)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || !loopbackHost(u.Hostname()) {
		return fmt.Errorf("Brain integration requires an http(s) loopback APP_URL")
	}
	project := p.options.Project
	if project == "" {
		project = cfg.App.BasePath
	}
	opts := scanner.Options{BuildTags: append([]string{"braindev"}, p.options.BuildTags...)}
	engine, err := transport.NewEngine(project, p.options.Snapshot, func(ctx context.Context) (*brain.Scan, error) {
		return scanner.Scan(ctx, project, opts)
	})
	if err != nil {
		return fmt.Errorf("Brain project: %w", err)
	}
	engine.SourceFingerprint = func(ctx context.Context) (string, error) {
		return scanner.InputFingerprint(ctx, project, opts)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err = engine.Refresh(ctx, true); err != nil {
		return fmt.Errorf("Brain scan: %w", err)
	}
	handler := localOnly(transport.NewHandler(engine, transport.HTTPOptions{
		Authority: u.Host, Scheme: u.Scheme,
		Background: func(ctx context.Context, work func(context.Context)) {
			laravel.Background(ctx, func(ctx context.Context) error {
				work(ctx)
				return nil
			})
		},
	}))
	app.Bare(func(route *routing.Router, cfg *config.Config) {
		route.Handle("/_laravel-brain", handler)
		route.Handle("/_laravel-brain/{path...}", handler)
	})
	return nil
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if err != nil || ip == nil || !ip.IsLoopback() {
			http.Error(w, "Brain is available only from this machine", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var _ laravel.Package = (*Package)(nil)
