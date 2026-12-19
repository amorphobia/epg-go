// epg-go collects public programme listings and serves a local guide.
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"epg-go/internal/collect"
	"epg-go/internal/config"
	"epg-go/internal/server"
	"epg-go/internal/store"
)

//go:embed channels.yaml
var defaults []byte

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	listen := flag.String("listen", ":8899", "HTTP 监听地址")
	path := flag.String("config", "", "频道 YAML 文件，默认读取当前目录的 channels.yaml，缺省时用内置配置")
	dbPath := flag.String("db", "epg.db", "SQLite 文件路径")
	once := flag.Bool("once", false, "采集一次后退出")
	offline := flag.Bool("offline", false, "只提供本地节目单，禁用采集")
	printConfig := flag.Bool("print-config", false, "输出内置频道 YAML 后退出")
	flag.Parse()
	if *printConfig {
		_, err := os.Stdout.Write(defaults)
		return err
	}
	if flag.NArg() != 0 || (*once && *offline) {
		return errors.New("参数冲突或包含额外参数，请使用 -help 查看用法")
	}
	cfg, err := loadConfig(*path)
	if err != nil {
		return err
	}
	db, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("打开数据库：%w", err)
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	c := collect.New(cfg, db)
	if *once {
		return c.Refresh(ctx, time.Now())
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: server.New(cfg, db), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("HTTP %s，%d 个频道，数据库 %s", listener.Addr(), len(cfg.Channels), *dbPath)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if !*offline {
			c.Run(ctx)
		}
	}()
	served := make(chan error, 1)
	go func() { served <- s.Serve(listener) }()
	select {
	case err = <-served:
		cancel()
	case <-ctx.Done():
		timeout, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		err = s.Shutdown(timeout)
	}
	<-done
	return err
}

func loadConfig(path string) (*config.Config, error) {
	useDefault := path == ""
	if useDefault {
		path = "channels.yaml"
	}
	data, err := os.ReadFile(path)
	if useDefault && errors.Is(err, os.ErrNotExist) {
		data = defaults
	} else if err != nil {
		return nil, err
	}
	return config.Parse(data)
}
