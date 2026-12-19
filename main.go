// epg-go collects public programme listings and serves a local guide.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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
	opts, err := parseOptions(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if opts.help {
		fmt.Print(usage)
		return
	}
	if err := run(opts); err != nil {
		log.Fatal(err)
	}
}

func run(opts options) error {
	if opts.printConfig {
		_, err := os.Stdout.Write(defaults)
		return err
	}
	cfg, err := loadConfig(opts.config, os.Executable)
	if err != nil {
		return err
	}
	db, err := store.Open(opts.db)
	if err != nil {
		return fmt.Errorf("打开数据库：%w", err)
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	c := collect.New(cfg, db)
	if opts.once {
		return c.Refresh(ctx, time.Now())
	}
	listener, err := net.Listen("tcp", opts.listen)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: server.New(cfg, db), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("HTTP %s，%d 个频道，数据库 %s", listener.Addr(), len(cfg.Channels), opts.db)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if !opts.offline {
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

// Resolve the executable only for automatic discovery. Explicit relative paths
// keep their usual meaning relative to the process working directory.
func loadConfig(path string, executable func() (string, error)) (*config.Config, error) {
	automatic := path == ""
	if automatic {
		exe, err := executable()
		if err != nil {
			return nil, fmt.Errorf("无法定位可执行文件：%w", err)
		}
		path = filepath.Join(filepath.Dir(exe), "channels.yaml")
	}
	data, err := os.ReadFile(path)
	if automatic && errors.Is(err, os.ErrNotExist) {
		return config.Parse(defaults)
	}
	if err != nil {
		return nil, err
	}
	cfg, err := config.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("配置文件 %s 无效：%w", path, err)
	}
	return cfg, nil
}
