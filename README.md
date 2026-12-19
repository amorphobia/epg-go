# EPG Go

面向 IPTV 的单进程节目单服务。一个原生可执行文件内含默认频道配置、覆盖率页面、节目时间轴和 SQLite 驱动。运行时只需可写的数据库目录，采集公开节目单需要联网。

## 快速启动

在 Windows PowerShell 中进入仓库目录，使用下方构建命令生成程序后运行

```powershell
.\bin\epg-go-windows-amd64-v2.exe
```

在 Linux 上可以复制对应架构的可执行文件，赋予执行权限后启动

```sh
chmod +x ./epg-go-linux-amd64-v2
./epg-go-linux-amd64-v2
```

打开 [覆盖率页面](http://127.0.0.1:8899/)。服务先开始监听，随后在后台采集。空库第一次启动时，页面可能短暂显示无数据。IPTV 播放器的 EPG 地址可填 `http://服务器地址:8899/epg.xml.gz`，播放列表的 `tvg-id` 填 [channels.yaml](channels.yaml) 中的外层 `id`。

默认监听 `:8899` 的全部网络接口，只提供只读 HTTP 接口，无内置认证。只在本机使用时可指定 `-listen 127.0.0.1:8899`。用 Ctrl+C 停止，重启会继续使用原库。

| 参数 | 用途 |
| --- | --- |
| `-listen :8899` | 监听地址及端口 |
| `-db epg.db` | SQLite 文件。父目录须已存在且可写 |
| `-config 文件路径` | 指定 YAML。显式指定的文件缺失或校验不通过会报错退出 |
| `-print-config` | 向标准输出写入内置 YAML 后退出 |
| `-once` | 采集一轮后退出，不启动 HTTP。已配置采集但所有源均无可用节目时退出码非零 |
| `-offline` | 仅用本地数据库提供查询，不联网、不启动定时采集。不能与 `-once` 同用 |

相对路径都从进程的**工作目录**解析。在 Windows 任务计划或其他进程管理器中，固定工作目录或传入绝对路径。建议只让一个进程负责同一数据库的采集。SQLite 使用 WAL，复制数据库前先停止服务，或用 SQLite 备份接口。

## 从覆盖率查看节目

打开[八天覆盖率](http://127.0.0.1:8899/)，搜索频道或筛选有缺失的日期。点击百分比即可查看该频道当天的节目。部分覆盖日会定位到当天第一处缺口。切回覆盖率时会标出刚查看的频道和日期。若原筛选条件会隐藏该频道，页面会清除筛选。

也可以直接打开[节目时间轴](http://127.0.0.1:8899/#timeline)。桌面按频道分行，节目块宽度对应播出时长。手机按单频道纵向排列。选择日期、频道及 1、3 或 6 小时窗口，点“现在”回到北京时间当前时段。点击节目可查完整名称、起止时间、时长、数据来源和上游提供的简介。用上一档、下一档查看很短的节目。

红线标记当前时间，正在播出的节目以浅绿色标出。黄色斜纹表示未收录的时段，灰色斜纹表示整日无数据时生成的整点占位。两者都不计入真实覆盖率。时间轴按需从本机加载单日数据，页面资源随程序打包，无需外部 CDN。

## 查询接口

| 路径 | 返回内容 |
| --- | --- |
| [/epg.xml](http://127.0.0.1:8899/epg.xml) | UTF-8 XMLTV，时间包含 `+0800` |
| [/epg.xml.gz](http://127.0.0.1:8899/epg.xml.gz) | 同一份 XMLTV 的 gzip 文件，类型为 `application/gzip` |
| [/epg.json](http://127.0.0.1:8899/epg.json) | 按频道、日期分组的 JSON，时间为 RFC 3339 |
| [/epg/20261219.xml](http://127.0.0.1:8899/epg/20261219.xml) | 路径中的 `YYYYMMDD` 指定单日 XMLTV，默认全部频道，可加 `?channel=CCTV1` |
| [/api/epg?ch=CCTV1&date=20261219](http://127.0.0.1:8899/api/epg?ch=CCTV1&date=20261219) | 单频道单日 JSON，`ch` 和 `date`（`YYYYMMDD`）各必填一次，返回下方结构中的一个频道和一天 |

前三个接口默认返回八天，支持可选的 `channel` 和 `date`（`YYYY-MM-DD`），可以单独或同时指定。所有接口按北京时间查询，日期应在过去 30 天至未来 7 天内。示例中的日期需换成该范围内的有效日期。日期无效、超出范围或缺少必填参数返回 400，频道 ID 精确匹配失败返回 404。

- `/epg.json?channel=CCTV1` 返回该频道默认八天。
- `/epg.xml?date=2026-12-19` 和 `/epg/20261219.xml` 返回相同的单日 XMLTV。
- `/epg.json?channel=CCTV5%2B&date=2026-12-19` 和 `/api/epg?ch=CCTV5%2B&date=20261219` 返回相同的单日 JSON。URL 里的加号要写作 `%2B`。

JSON 结构示例，示意只有一段真实节目的日期

```json
{
  "channels": [{
    "id": "CCTV1",
    "name": "CCTV-1 综合",
    "days": [{
      "date": "2026-12-19",
      "source": "cctv",
      "placeholder": false,
      "programmes": [{
        "start": "2026-12-19T19:00:00+08:00",
        "stop": "2026-12-19T19:30:00+08:00",
        "title": "新闻联播"
      }]
    }]
  }]
}
```

## 频道与来源

默认使用工作目录下的 `channels.yaml`，文件不存在时自动使用编译进程序的同一份配置。也可以导出为独立文件，修改后用 `-config` 指向它。修改配置后需重启。不要把私有 URL 写入准备分发的内置文件。

```powershell
.\bin\epg-go-windows-amd64-v2.exe -print-config | Set-Content -Encoding utf8 channels.local.yaml
.\bin\epg-go-windows-amd64-v2.exe -config channels.local.yaml
```

内置 52 个频道，包含 18 个央视、32 个卫视、CETV1 和 CGTN 英语。48 个频道配置了两个来源。海南卫视、陕西卫视、CETV1 和 CGTN 英语只配置了 XMLTV。示例片段如下

```yaml
sources:
  cctv:
    type: cctv
    url: https://api.cntv.cn/epg/getEpgInfoByChannelNew
  zsdc:
    type: xmltv
    url: https://epg.zsdc.eu.org/t.xml.gz
channels:
  - id: CCTV9
    name: CCTV-9 纪录
    feeds:
      - {source: cctv, id: cctvjilu}
      - {source: zsdc, id: CCTV9}
  - id: local
    name: 本地频道
    feeds: []
```

- 外层 `id` 是稳定的本地标识和数据库查询键。改名保留 `id` 即可延续历史。每个频道的 `feeds` 按优先级从高到低排列，每个来源最多出现一次，同一来源的同一上游标识不能分配给多个频道。
- `cctv` 使用[央视网节目单](https://tv.cctv.com/epg/)的按日接口。上游使用内部频道编码，例如纪录频道为 `cctvjilu`。无效编码可能导致整批查询失败，增加频道时请核对。
- `xmltv` 支持普通 XML 和 gzip。内置来源为 [suzukua/epg](https://github.com/suzukua/epg)。优先用 XMLTV 的 `channel id`，没有有效节目才用 `display-name` 精确匹配。重名时选有可用节目的最小字典序 ID。缺少时区时按北京时间处理。缺少结束时间时尝试用同一上游频道下一档的开始时间推断。
- 仅配置可信来源。上游接口、频道编码、可回看天数和预告范围都可能改变。代码采用 [AGPL-3.0-only](LICENSE)。上游节目数据的使用与分发请遵循各自的条款。

## 更新和故障处理

1. 所有自然日采用北京时间（UTC+8）。默认窗口为过去六天、今天和明天。启动时和之后每五小时采集，按轮串行执行。每轮更新默认窗口并尽量预取至第七天。每次请求超时 45 秒，解压后的 XMLTV 限制 128 MiB，央视单批限制 8 MiB。
2. 启动时优先加载批量 XMLTV，再按日批量查询央视网。近六天每轮重查。更早的历史若缺失或不足 12 小时，会尝试回补，最远 30 天。每轮清理 30 个完整历史自然日之前的数据。没有可回溯来源的频道随日常采集逐步积累。
3. 按日期切分跨午夜节目。去掉无效时段、重复和被完全包含的条目，两个节目部分重叠时将前一档截到后一档起点。只在同一来源内部处理这些冲突。
4. **一个频道一天只保留一份真实节目单**。先比较去重后的总覆盖时长。不同源都达到 23 小时，或覆盖相同时，优先选用 `feeds` 中排在前面的来源。同一来源的新数据覆盖不缩水时可更新修正。网络错误、损坏的下载和空响应都不会清空已有记录。SQLite 保存选定的节目、覆盖秒数、来源和更新时间，不保留每次修订的快照。
5. 过滤“暂无导播信息”“暂无节目单”“暂无节目信息”“精彩节目”等明确占位标题。整天没有真实记录时，导出临时生成 24 个一小时的“精彩节目”，JSON 的 `placeholder` 为 `true`，`source` 为空。部分覆盖的日期保留真实缺口。覆盖率页按去重后的真实节目时长统计，整分钟向下取整，占位不计入。

## 构建与验证

需要 Go 1.26 或更新版本。无需 C 编译器。仓库根目录执行

```powershell
go test ./...
go vet ./...
.\scripts\build.ps1
```

[构建脚本](scripts/build.ps1) 默认输出 `bin/` 下的 Windows amd64 v2、Linux amd64 v2 和 Linux arm64，支持用 `-Targets 'windows/amd64'` 选定目标。amd64 使用 `GOAMD64=v2`，更老的仅支持 v1 的处理器需要另行编译。也可以直接用 Go 工具链交叉构建

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOAMD64=v2 go build -trimpath -ldflags="-s -w" -o epg-go.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v2 go build -trimpath -ldflags="-s -w" -o epg-go .
```

单元测试仅使用本地样本、临时 SQLite 和回环 HTTP，不请求真实上游。可额外用 Node.js 运行 `node --test internal/dashboard/schedule.test.mjs` 验证时区、节目缺口和覆盖率，构建与部署不依赖 Node.js。要检查来源可用性，可对独立库先运行 `-once -db check.db`，再运行 `-offline -db check.db` 检查页面和导出。开发约定见 [AGENTS.md](AGENTS.md)，实施阶段见 [PLAN.md](PLAN.md)。
