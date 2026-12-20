package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const usage = `用法  epg-go [选项]

  -l, --listen ADDR    HTTP 监听地址，默认 :8899
  -d, --db FILE        SQLite 文件，默认工作目录下的 data/epg.db
  -c, --config FILE    指定频道 YAML，省略时先查工作目录下的 data/channels.yaml，再用内置配置
  -p, --print-config   输出内置频道 YAML 后退出
  -o, --once           采集一次后退出
  -n, --offline        仅提供本地节目单，禁用采集
      --db-stats       查看已有数据库的空间占用和回收模式后退出
      --vacuum         整理已有数据库并启用增量回收后退出，建议先停止服务并备份
  -v, --version        输出版本号后退出
  -h, --help           显示帮助

采集代理环境变量  HTTP_PROXY、HTTPS_PROXY、NO_PROXY
`

type options struct {
	listen, db, config         string
	once, offline, printConfig bool
	version, help              bool
	dbStats, vacuum            bool
}

func parseOptions(args []string) (options, error) {
	opts := options{listen: ":8899", db: defaultDBPath}
	for len(args) > 0 {
		name, value, inline := strings.Cut(args[0], "=")
		args = args[1:]
		// Match the prefix too. Go's flag package treats -config and --config alike.
		var text *string
		var toggle *bool
		switch name {
		case "--listen", "-l":
			text = &opts.listen
		case "--db", "-d":
			text = &opts.db
		case "--config", "-c":
			text = &opts.config
		case "--once", "-o":
			toggle = &opts.once
		case "--offline", "-n":
			toggle = &opts.offline
		case "--print-config", "-p":
			toggle = &opts.printConfig
		case "--db-stats":
			toggle = &opts.dbStats
		case "--vacuum":
			toggle = &opts.vacuum
		case "--version", "-v":
			toggle = &opts.version
		case "--help", "-h":
			toggle = &opts.help
		default:
			return opts, fmt.Errorf("不支持的参数 %q，长参数以 -- 开头，单字母短参数以 - 开头", name)
		}
		if text != nil {
			if !inline {
				if len(args) == 0 || strings.HasPrefix(args[0], "-") {
					return opts, fmt.Errorf("%s 缺少参数值", name)
				}
				value, args = args[0], args[1:]
			}
			if strings.TrimSpace(value) == "" {
				return opts, fmt.Errorf("%s 的值不能为空", name)
			}
			*text = value
			continue
		}
		*toggle = true
		if inline {
			b, err := strconv.ParseBool(value)
			if err != nil {
				return opts, fmt.Errorf("%s 需要布尔值", name)
			}
			*toggle = b
		}
	}
	if opts.once && opts.offline {
		return opts, errors.New("--once 和 --offline 不能同时使用")
	}
	if opts.dbStats && opts.vacuum {
		return opts, errors.New("--db-stats 和 --vacuum 不能同时使用")
	}
	if (opts.dbStats || opts.vacuum) && (opts.once || opts.offline || opts.printConfig) {
		return opts, errors.New("数据库维护命令不能与 --once、--offline 或 --print-config 同时使用")
	}
	return opts, nil
}
