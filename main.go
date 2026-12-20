// epg-go collects public programme listings and serves a local guide.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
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
	"epg-go/internal/model"
	"epg-go/internal/server"
	"epg-go/internal/store"
)

//go:embed channels.yaml
var defaults []byte

// Release builds set this with -ldflags "-X main.version=...".
var version = "dev"

const dataDir = "data"

var defaultDBPath = filepath.Join(dataDir, "epg.db")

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
	if opts.version {
		fmt.Println(version)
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
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if opts.dbStats || opts.vacuum {
		return databaseCommand(ctx, opts, os.Stdout)
	}
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return err
	}
	if filepath.Clean(opts.db) == defaultDBPath {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return fmt.Errorf("创建数据目录失败：%w", err)
		}
	}
	db, err := store.Open(opts.db)
	if err != nil {
		return fmt.Errorf("打开数据库：%w", err)
	}
	defer db.Close()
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

func mib(bytes int64) float64 { return float64(bytes) / (1 << 20) }

func databaseCommand(ctx context.Context, opts options, out io.Writer) error {
	if opts.vacuum {
		before, after, err := store.Vacuum(ctx, opts.db)
		if err != nil {
			return fmt.Errorf("整理数据库 %s 失败：%w", opts.db, err)
		}
		_, err = fmt.Fprintf(out, `数据库整理完成  %s
主库文件大小    %.2f MiB → %.2f MiB
WAL 文件大小    %.2f MiB → %.2f MiB
自动回收模式    %s → %s
`, opts.db, mib(before.FileBytes), mib(after.FileBytes),
			mib(before.WALBytes), mib(after.WALBytes), before.AutoVacuum, after.AutoVacuum)
		return err
	}

	stats, err := store.Inspect(ctx, opts.db)
	if err != nil {
		return fmt.Errorf("查看数据库 %s 失败：%w", opts.db, err)
	}
	_, err = io.WriteString(out, statsReport(opts.db, stats))
	return err
}

func statsReport(path string, stats store.Stats) string {
	extra := ""
	if !stats.LastSuccess.IsZero() {
		extra = "上次采集成功    " + stats.LastSuccess.In(model.Zone).Format(time.DateTime) + "（北京时间）\n"
	}
	if stats.AutoVacuum == "NONE" {
		extra += "如需启用增量回收，请先停止服务并备份数据库，再对该库运行 --vacuum。\n"
	}
	return fmt.Sprintf(`数据库路径      %s
主库文件大小    %.2f MiB
逻辑页面空间    %.2f MiB（%d 页）
已用页面空间    %.2f MiB
空闲页面空间    %.2f MiB（%d 页）
空闲比例        %.2f%%
WAL 文件大小    %.2f MiB
页面大小        %d B
自动回收模式    %s
%s`, path, mib(stats.FileBytes), mib(stats.SizeBytes()), stats.Pages,
		mib(stats.SizeBytes()-stats.FreeBytes()), mib(stats.FreeBytes()), stats.FreePages,
		stats.FreePercent(), mib(stats.WALBytes), stats.PageSize, stats.AutoVacuum, extra)
}

func loadConfig(path string) (*config.Config, error) {
	automatic := path == ""
	if automatic {
		path = filepath.Join(dataDir, "channels.yaml")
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
