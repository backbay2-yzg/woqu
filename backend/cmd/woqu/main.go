package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"woqu/backend/internal/config"
	"woqu/backend/internal/db"
	"woqu/backend/internal/handlers"
	"woqu/backend/internal/services"
	"woqu/backend/internal/version"
)

// debouncedEmbedder coalesces rapid page saves per pageID and bounds concurrent embedding jobs.
type debouncedEmbedder struct {
	ctx    context.Context
	cancel context.CancelFunc
	fn     func(ctx context.Context, pageID string) error
	delay  time.Duration
	sem    chan struct{}

	mu     sync.Mutex
	closed bool
	timers map[string]*time.Timer
	wg     sync.WaitGroup
}

func newDebouncedEmbedder(parent context.Context, delay time.Duration, maxConcurrent int, fn func(ctx context.Context, pageID string) error) *debouncedEmbedder {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	ctx, cancel := context.WithCancel(parent)
	return &debouncedEmbedder{
		ctx:    ctx,
		cancel: cancel,
		fn:     fn,
		delay:  delay,
		sem:    make(chan struct{}, maxConcurrent),
		timers: make(map[string]*time.Timer),
	}
}

func (e *debouncedEmbedder) Schedule(pageID string) {
	if pageID == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	if old, ok := e.timers[pageID]; ok {
		old.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(e.delay, func() {
		e.mu.Lock()
		if e.closed || e.timers[pageID] != timer {
			e.mu.Unlock()
			return
		}
		delete(e.timers, pageID)
		e.wg.Add(1)
		e.mu.Unlock()

		defer e.wg.Done()
		select {
		case e.sem <- struct{}{}:
			defer func() { <-e.sem }()
		case <-e.ctx.Done():
			return
		}

		jobCtx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
		defer cancel()
		if err := e.fn(jobCtx, pageID); err != nil && e.ctx.Err() == nil {
			slog.Debug("async page embedding skipped or failed", "page_id", pageID, "error", err)
		}
	})
	e.timers[pageID] = timer
}

func (e *debouncedEmbedder) Shutdown() {
	e.mu.Lock()
	e.closed = true
	for id, t := range e.timers {
		t.Stop()
		delete(e.timers, id)
	}
	e.mu.Unlock()

	e.cancel()
	e.wg.Wait()
}

func main() {
	showVersion := flag.Bool("version", false, "Print version information and exit")
	showVersionShort := flag.Bool("v", false, "Print version information and exit (shorthand)")
	flag.Parse()

	if *showVersion || *showVersionShort {
		fmt.Printf("woqu %s (commit: %s, built: %s)\n", version.Version, version.Commit, version.BuildTime)
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		slog.Error("failed to open sqlite db", "path", cfg.DBPath, "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := store.Checkpoint(); err != nil {
			slog.Warn("sqlite wal checkpoint failed on shutdown", "error", err)
		}
		if err := store.Close(); err != nil {
			slog.Warn("sqlite close failed", "error", err)
		}
	}()

	authSvc := services.NewAuthService(store, cfg)
	verSvc := services.NewVersionService(store)
	linkSvc := services.NewLinkService(store)
	pageSvc := services.NewPageService(store, verSvc, linkSvc)
	dbSvc := services.NewDatabaseService(store, pageSvc)
	searchSvc := services.NewSearchService(store)
	aiSvc := services.NewAIService(store, cfg, pageSvc, dbSvc)
	agentSvc := services.NewAIAgentService(store, aiSvc, searchSvc, pageSvc, dbSvc, verSvc)
	tplSvc := services.NewTemplateService(store, pageSvc)
	shareSvc := services.NewShareService(store, pageSvc, dbSvc)
	clipperSvc := services.NewClipperService(cfg, pageSvc, aiSvc)
	assetSvc := services.NewAssetService(store, cfg)
	ioSvc := services.NewIOService(pageSvc, dbSvc, assetSvc)

	// Wire embedding function and debounced, bounded async indexing callback
	searchSvc.SetEmbedFunc(aiSvc.ComputeEmbeddings)
	embedder := newDebouncedEmbedder(context.Background(), 1500*time.Millisecond, 2, searchSvc.IndexPageEmbeddings)
	pageSvc.SetOnPageIndexed(embedder.Schedule)

	if authSvc.IsInitialized() {
		pageSvc.SeedWelcomeWorkspace(dbSvc)
	}

	srv := &handlers.Server{
		Cfg:      cfg,
		Store:    store,
		Auth:     authSvc,
		Pages:    pageSvc,
		Versions: verSvc,
		Links:    linkSvc,
		DBs:      dbSvc,
		Search:   searchSvc,
		AI:       aiSvc,
		Agent:    agentSvc,
		Template: tplSvc,
		Share:    shareSvc,
		Clipper:  clipperSvc,
		IO:       ioSvc,
		Assets:   assetSvc,
	}

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handlers.NewRouter(srv),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	serverErrCh := make(chan error, 1)
	go func() {
		slog.Info("Woqu server listening",
			"url", "http://localhost:"+cfg.Port,
			"data_dir", cfg.DataDir,
			"version", version.Version,
			"commit", version.Commit,
		)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case sig := <-stop:
		slog.Info("shutdown signal received", "signal", sig.String())
	case err := <-serverErrCh:
		if err != nil {
			slog.Error("http server error", "error", err)
			embedder.Shutdown()
			os.Exit(1)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		slog.Warn("http server graceful shutdown error", "error", err)
	}
	embedder.Shutdown()
	slog.Info("Woqu server stopped cleanly")
}
