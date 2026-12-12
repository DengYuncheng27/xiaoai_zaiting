package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"zaiting/internal/home"
	"zaiting/internal/media"
	"zaiting/internal/player"
)

//go:embed web
var assets embed.FS

func main() {
	address := flag.String("listen", "127.0.0.1:18562", "HTTP listen address")
	origin := flag.String("origin", "", "LAN origin reachable by Xiaomi speakers")
	mode := flag.String("mode", "demo", "demo or home")
	dir := flag.String("data", "data", "private storage root")
	code := flag.Bool("setup-code", false, "print the single-use setup code if still active")
	probe := flag.Bool("probe-audio", false, "with -check, validate a sample MP3 and seek without connecting to any speaker")
	check := flag.Bool("check", false, "read-only check of device and administrator library counts")
	pair := flag.Bool("pair-only", false, "allow sign-in and library reads only")
	flag.Parse()
	if *check {
		c, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := home.Check(c, *dir, os.Stdout, *probe); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *code {
		b, err := os.ReadFile(filepath.Join(*dir, "setup.txt"))
		if err != nil {
			log.Fatal("初始化码不存在或已使用")
		}
		fmt.Print(string(b))
		return
	}
	if *mode != "demo" && *mode != "home" {
		log.Fatal("未知运行模式")
	}
	cfg := home.Config{Dir: *dir, Demo: *mode == "demo", Origin: strings.TrimSuffix(*origin, "/"), PairOnly: *pair}
	app, err := home.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !cfg.Demo && !cfg.PairOnly {
		hub := &media.Hub{Origin: cfg.Origin}
		if err := app.Attach(func(id, model string) player.Device { return media.New(app.Xiaomi(), hub, app.Resolve, id, model) }, hub); err != nil {
			log.Fatal(err)
		}
	}
	go app.Run(ctx)
	web, _ := fs.Sub(assets, "web")
	srv := &http.Server{Addr: *address, Handler: app.Handler(http.FileServer(http.FS(web))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 70 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
		app.Save()
		close(done)
	}()
	log.Printf("在听 · %s · %s", *mode, *address)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}
