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
	"zaiting/internal/output"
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
	check := flag.Bool("check", false, "read-only check of device and library counts, or sender discovery with -miplay")
	pair := flag.Bool("pair-only", false, "allow sign-in and library reads only")
	sender := flag.String("miplay", "", "check and save a local sender URL (token from stdin), or off")
	install := flag.Bool("miplay-install", false, "with -miplay, set up the first sender for bound speakers, or with -check verify the saved sender")
	outputs := flag.Bool("install-outputs", false, "create initial private desktop pairings from stdin")
	flag.Parse()
	if *outputs {
		if err := output.Install(*dir, os.Stdin); err != nil {
			log.Fatal("没有写入电脑扬声器配对文件，请检查配置或已有配对")
		}
		return
	}
	if *install {
		switch {
		case *check && *sender == "":
			n, err := home.CheckBoundSender(*dir)
			if err != nil {
				log.Fatal(err)
			}
			fmt.Printf("MiPlay bound devices: %d\n", n)
		case !*check && *sender != "":
			if err := home.InstallSender(*dir, *sender, os.Stdin); err != nil {
				log.Fatal(err)
			}
		default:
			log.Fatal("请指定 -miplay 地址或 -check 检查现有全屋播放设置")
		}
		return
	}
	if *sender != "" && *check {
		n, err := home.CheckSender(*sender, os.Stdin)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("MiPlay devices: %d\n", n)
		return
	}
	if *sender != "" {
		if err := home.ConfigureSender(*dir, *sender, os.Stdin); err != nil {
			log.Fatal(err)
		}
		fmt.Println("全屋播放设置已保存，重启在听后生效")
		return
	}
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
	if !cfg.Demo && !cfg.PairOnly {
		bridge, err := home.LoadSender(*dir)
		if err != nil {
			log.Print("未启用全屋播放，请检查发送端配置")
		}
		paired, err := output.Open(*dir)
		if err != nil {
			log.Print("未启用电脑扬声器，请检查配对设置")
		} else if paired != nil {
			if bridge == nil {
				bridge = &media.MiPlay{}
			}
			bridge.Outputs = paired
			defer paired.Close()
		}
		cfg.MiPlay = bridge
	}
	app, err := home.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !cfg.Demo {
		if err := app.StartVerification(ctx, *address); err != nil {
			log.Print("网易云安全验证页未启用，其他功能仍可使用。请检查内网监听地址和验证端口")
		}
	}
	if !cfg.Demo && !cfg.PairOnly {
		hub := &media.Hub{Origin: cfg.Origin}
		if err := app.Attach(func(id, model string) player.Device {
			s := media.New(app.Xiaomi(), hub, app.Resolve, id, model)
			s.Binding = app.MusicBinding
			return s
		}, hub); err != nil {
			log.Fatal(err)
		}
	}
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		app.Run(ctx)
	}()
	web, _ := fs.Sub(assets, "web")
	srv := &http.Server{Addr: *address, Handler: app.Handler(http.FileServer(http.FS(web))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 70 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
		select {
		case <-workersDone:
		case <-c.Done():
		}
		app.Save()
		close(done)
	}()
	log.Printf("在听 · %s · %s", *mode, *address)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}
