# EPG Go

面向 IPTV 的单进程节目单服务。一个原生可执行文件内含默认频道配置、覆盖率页面、节目时间轴、节目搜索和 SQLite 驱动。运行时只需可写的数据库目录，采集公开节目单需要联网。

## 快速启动

从 [GitHub Releases](https://github.com/amorphobia/epg-go/releases) 下载对应平台的可执行文件，或按[构建与验证](#构建与验证)自行编译。需要跟随 `master` 更新时，可选择 [latest 预发布版](https://github.com/amorphobia/epg-go/releases/tag/latest)。

Windows 用户可把下载的程序放入 `bin` 目录，在上一级目录用 PowerShell 运行

```powershell
.\bin\epg-go-windows-amd64.exe
```

在 Linux 上可以复制对应架构的可执行文件，赋予执行权限后启动

```sh
chmod +x ./epg-go-linux-amd64
./epg-go-linux-amd64
```

打开 [覆盖率页面](http://127.0.0.1:8899/)。服务先开始监听，随后在后台采集。空库第一次启动时，页面可能短暂显示无数据。IPTV 播放器的 EPG 地址可填 `http://服务器地址:8899/epg.xml.gz`，播放列表的 `tvg-id` 填 [channels.yaml](channels.yaml) 中的外层 `id`。

默认监听 `:8899` 的全部网络接口，只提供只读 HTTP 接口，无内置认证。只在本机使用时可指定 `--listen 127.0.0.1:8899`。用 Ctrl+C 停止。

## 数据目录

默认配置和数据库都位于**启动进程的工作目录**下。比如在 `C:\EPG` 中运行 `.\bin\epg-go-windows-amd64.exe`，程序使用以下路径。

| 路径 | 用途 |
| --- | --- |
| `data/channels.yaml` | 可选的频道配置。文件不存在时使用内置配置，不会自动写出 YAML |
| `data/epg.db` | SQLite 数据库。首次启动服务或运行 `--once` 时自动创建缺失的 `data` 目录和数据库 |

使用 Scoop 时，如果要持久化安装目录下的 `data`，请让启动脚本先切换到安装目录，再运行程序。计划任务或系统服务也应固定工作目录。换一个工作目录启动，程序会使用另一套配置和数据库。

升级后不会自动查找或迁移旧路径的文件。要沿用原配置和节目历史，可停服后将它们放到上述位置，也可以用 `--config` 和 `--db` 指定原路径。SQLite 使用 WAL，移动数据库时请一并保留同名的 `-wal` 和 `-shm` 文件（如有）。只让一个进程负责同一数据库的采集。

## 启动参数

长参数必须以 `--` 开头，单字母短参数必须以 `-` 开头。升级时请同步修改启动脚本和计划任务，例如将 `-config` 改为 `--config` 或 `-c`，将 `-print-config` 改为 `--print-config` 或 `-p`。旧的单连字符长参数会报错退出。

| 长参数 | 短参数 | 用途 |
| --- | --- | --- |
| `--listen ADDR` | `-l` | HTTP 监听地址及端口，默认 `:8899` |
| `--db FILE` | `-d` | SQLite 文件，默认 `data/epg.db`。自定义路径的父目录须已存在且可写 |
| `--config FILE` | `-c` | 指定频道 YAML，优先于 `data/channels.yaml` |
| `--print-config` | `-p` | 向标准输出写入内置 YAML 后退出，不读取外部配置 |
| `--once` | `-o` | 采集一轮后退出，不启动 HTTP。已配置采集但所有源均无可用节目时退出码非零 |
| `--offline` | `-n` | 仅用本地数据库提供查询，不联网、不启动定时采集。不能与 `--once` 同用 |
| `--db-stats` | — | 只读查看已有节目单库的空间、回收模式和最近成功采集时间后退出 |
| `--vacuum` | — | 完整整理已有节目单库并启用增量回收，输出整理前后的大小和模式后退出 |
| `--version` | `-v` | 向标准输出写入一行版本号后退出，不读取配置、不打开数据库、不启动服务 |
| `--help` | `-h` | 显示帮助后退出 |

运行 `.\bin\epg-go-windows-amd64.exe -v` 或 `./epg-go-linux-amd64 --version` 即可查看版本。正式版输出完整标签名（如 `v0.1.1`），`master` 预发布版输出 `latest-` 加提交号的前 7 位（如 `latest-7341d7e`），本地构建默认输出 `dev`。

带值的参数支持空格和等号，例如 `--config channels.local.yaml`、`-c channels.local.yaml` 和 `--config=channels.local.yaml`。文件名以连字符开头时使用等号或加上目录前缀。

`--config` 和 `--db` 分别覆盖各自的默认路径。显式指定的相对路径从工作目录解析，不会额外加上 `data/` 前缀。

## 采集代理

启动前可在服务进程的环境中设置 `HTTP_PROXY` 和 `HTTPS_PROXY`。央视网和 XMLTV 采集按目标 URL 的协议分别使用这两个变量。默认节目源使用 HTTPS，请设置 `HTTPS_PROXY`。两个变量可以填写同一个支持 CONNECT 的 HTTP 代理地址。

以下 PowerShell 示例使用本机 7890 端口的代理，地址和端口请按实际情况修改。

```powershell
$env:HTTP_PROXY = "http://127.0.0.1:7890"
$env:HTTPS_PROXY = "http://127.0.0.1:7890"
$env:NO_PROXY = "localhost,127.0.0.1,.example.org"
.\bin\epg-go-windows-amd64.exe
```

Linux 可为单次采集指定代理。

```sh
HTTP_PROXY=http://127.0.0.1:7890 HTTPS_PROXY=http://127.0.0.1:7890 ./epg-go-linux-amd64 --once
```

`NO_PROXY` 接受逗号分隔的主机名、域名或 IP，匹配时直连。localhost 和回环地址默认直连。未设置对应代理时也会直连。修改环境变量后重启服务。代理只用于访问上游，不改变本机 HTTP 监听地址。

## 上海 IPTV 和全国频道

内置 709 个入口，按 38 个分组排列。排除同播和兼容别名后有 697 个独立节目单 ID，其中 691 个配置了来源，388 个配置了多个来源。不同地区和运营商的实际频道包可能不同。

- **上海 IPTV** 沿用[上海电信公开清单](https://github.com/ihipop/Shanghai-IPTV/blob/bb98bef892f29d98bde21ac44fedb82f2db8b223/tel_mu.m3u8)的顺序。113 个入口对应 102 个 `tvg-id`，可直接使用原列表。11 条 4K 线路复用普通频道的节目，如 `东方卫视4K` 与 `东方卫视`。独立的 `CCTV4K` 有自己的节目单。
- **地方频道** 在上海之外为内地 30 个省级地区补充了 498 个频道，涵盖地方卫视、地面频道及部分市县台。另有上海其他、央视其他、全国其他、IPTV 专区和港澳台分组。已在上海 IPTV 收录的频道不再按属地重复列出。查找全部央视或卫视可选“全部分组”后搜索。
- **缺失节目** 茶频道、BesTV电影介绍、IPTV测试、BesTV电影、BesTV记录和 BesTV动画 暂无可靠映射。家庭理财已配置两路来源，可能只有历史节目。可在覆盖率页区分真实节目、部分覆盖和全天占位。

打开[上海 IPTV 覆盖率](http://127.0.0.1:8899/?group=上海IPTV)、[上海节目时间轴](http://127.0.0.1:8899/?group=上海IPTV#timeline)或[上海节目搜索](http://127.0.0.1:8899/?group=上海IPTV#search)。页面顶部的分组选择同时作用于三个视图和三个下载链接。只需上海频道时，播放器可订阅 `http://服务器地址:8899/epg.xml.gz?group=上海IPTV`。若客户端不支持中文 URL，可用 `?group=%E4%B8%8A%E6%B5%B7IPTV`。

## 搜节目和找回看

打开[节目搜索](http://127.0.0.1:8899/#search)，输入节目名即可跨频道查找。默认选中「八天」和「全部场次」，与覆盖率页共用北京时间过去六天、今天、明天这八个自然日。正在播的节目排在最前，随后是按开播时间排列的预告，最后是最近结束的已播场次。

- **找回看**。例如[搜索已播的新闻联播](http://127.0.0.1:8899/#search?q=新闻联播&status=past)，也可以选「已播」保留原来的日期范围。点击结果定位到时间轴上的节目，返回后保留搜索条件和列表位置。服务只提供节目时间和频道，能否回看取决于 IPTV 服务。
- **找重播**。在时间轴选中节目后，点击「搜索同名节目」，查看当前分组八天内完整标题相同的场次。共用一份节目单的频道在一行内列出，独立重播分别展示。跨午夜的节目按自然日分段显示。
- **扩大范围**。可选过去 30 天、今天至未来第 7 天或指定单日。时间轴可临时打开八天以外的日期，覆盖率仍显示原来的八天。只搜索已采集的真实标题，简介和整点占位不参与匹配。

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
| [/api/search?q=新闻联播](http://127.0.0.1:8899/api/search?q=新闻联播) | 按标题搜索真实节目，默认返回八天内所有状态的匹配场次，见[节目搜索 API](#节目搜索-api) |

首页和所有接口都接受可选参数 `group`，精确匹配 YAML 分组名。省略或留空时返回全部分组。分组仅筛选输出，后台仍采集配置中的所有频道。重复指定分组返回 400，未知分组或频道不属于该组返回 404。

前三个接口默认返回八天，支持可选的 `channel` 和 `date`（`YYYY-MM-DD`），可以单独或同时指定。所有接口按北京时间查询，日期应在过去 30 天至未来 7 天内。示例中的日期需换成该范围内的有效日期。日期无效、超出范围或缺少必填参数返回 400，频道 ID 精确匹配失败返回 404。

- `/epg.json?channel=CCTV1` 返回该频道默认八天。
- `/epg.json?group=江苏&date=2026-12-19` 返回江苏分组当天的节目。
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

### 节目搜索 API

使用 `GET /api/search`，例如 `/api/search?q=足球&group=上海IPTV&status=past`。客户端应对查询值进行 URL 编码，空格可写成 `%20`，字面加号写成 `%2B`。

| 参数 | 说明 |
| --- | --- |
| `q` | 必填，1 至 64 个字符。标题包含用空白分隔的全部关键词即可，忽略英文大小写。例如 `q=航拍%20四川` |
| `exact` | 默认 `0`。设为 `1` 时按完整标题匹配，保留内部空格，允许最长 512 个字符 |
| `ch`、`group` | 可单独或同时指定频道 ID 和分组。按所选范围合并共用同一节目单的线路 |
| `from`、`to` | 北京时间 `YYYYMMDD`，含起止两天。省略两项时与覆盖率相同，只给一项时仅查该日。可查过去 30 天至未来 7 天 |
| `status` | `all`（默认，包含已播）、`live`（正在播）、`upcoming`（待播）、`past`（已播）。开始时刻计入正在播，结束时刻计入已播 |
| `limit`、`cursor` | 每页默认 30 条，最多 100 条。有下一页时保留所有原查询参数，并附加返回的 `next_cursor` 作为 `cursor` |

例如一次搜索命中一个场次，返回的时间采用 RFC 3339。

```json
{
  "as_of": "2026-12-19T20:00:00+08:00",
  "items": [{
    "title": "新闻联播",
    "start": "2026-12-19T19:00:00+08:00",
    "stop": "2026-12-19T19:30:00+08:00",
    "status": "past",
    "source": "cctv",
    "channels": [{"id": "CCTV1", "name": "CCTV-1 综合", "group": "上海IPTV"}]
  }],
  "next_cursor": null
}
```

没有匹配时 `items` 为空数组，最后一页的 `next_cursor` 为 `null`。翻页沿用首次查询的 `as_of` 判定日期和播出状态，节目单更新仍可能改变结果。服务重启后需从第一页重新查询。参数重复、日期或游标无效返回 400，频道或分组不存在返回 404。

## 频道与来源

分发时只需提供可执行文件。启动时按以下顺序选择一份配置，外部配置完整替代内置配置，彼此不合并。

1. 指定了 `--config FILE` 或 `-c FILE` 时，只读取指定文件。文件不存在、不可读或校验失败都会报错退出。
2. 省略该参数时，读取工作目录下的 `data/channels.yaml`。文件存在但不可读或校验失败时也会报错退出。
3. `data/channels.yaml` 不存在时，使用构建时内置的默认配置。

首次自定义频道时，可以把内置配置导出到 `data`，编辑后启动。已有配置时跳过导出，修改后重启服务。仓库根目录的 `channels.yaml` 用于编译，请勿在其中写入私有 URL。

```powershell
New-Item -ItemType Directory -Force -Path .\data | Out-Null
if (-not (Test-Path -LiteralPath .\data\channels.yaml)) {
    .\bin\epg-go-windows-amd64.exe --print-config | Set-Content -Encoding utf8 .\data\channels.yaml
}
.\bin\epg-go-windows-amd64.exe
```

升级时保留了原有 52 个频道的 ID 和来源顺序，原 SQLite 库可继续使用。上海清单的 `CGTN` 复用 `CGTN英语` 的历史。使用自定义配置时，可用 `--print-config` 将新版内置配置导出到新文件，再合并自己的设置。以下为配置片段。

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
    group: 上海IPTV
    feeds:
      - {source: cctv, id: cctvjilu}
      - {source: zsdc, id: CCTV9}
  - id: CCTV16
    name: CCTV-16 奥林匹克
    group: 上海IPTV
    feeds: [{source: zsdc, id: CCTV16}]
  - id: CCTV164K
    name: CCTV16「4K」
    group: 上海IPTV
    schedule: CCTV16
  - id: local
    name: 本地频道
    feeds: []
```

- 外层 `id` 是稳定的本地标识和数据库查询键。改名保留 `id` 即可延续历史。每个频道的 `feeds` 按优先级从高到低排列，每个来源最多出现一次，同一来源的同一上游标识不能分配给多个频道。
- `group` 可省略，未分组频道在“全部分组”下可见。`schedule` 只适用于同播或兼容别名，必须指向已有的非别名频道，可以跨组，不能同时写 `feeds`。别名保留自己的导出 ID 和名称，和原频道共享节目及覆盖率。
- `cctv` 使用[央视网节目单](https://tv.cctv.com/epg/)的按日接口。上游使用内部频道编码，例如纪录频道为 `cctvjilu`。无效编码可能导致整批查询失败，增加频道时请核对。
- `xmltv` 支持普通 XML 和 gzip。默认使用 [zsdc](https://github.com/suzukua/epg)、[erw 镜像](https://github.com/taksssss/tv)和[光屿](https://sumingyd.github.io/guangyu/)。优先用 XMLTV 的 `channel id`，没有有效节目才用 `display-name` 精确匹配。重名时选有可用节目的最小字典序 ID。缺少时区时按北京时间处理。缺少结束时间时尝试用同一上游频道下一档的开始时间推断。
- 仅配置可信来源。上游接口、频道编码、可回看天数和预告范围都可能改变。代码采用 [AGPL-3.0-only](LICENSE)。上游节目数据的使用与分发请遵循各自的条款。

## 更新和故障处理

1. 所有自然日采用北京时间（UTC+8）。默认窗口为过去六天、今天和明天。启动时和之后每五小时采集，按轮串行执行。每轮更新默认窗口并尽量预取至第七天。每次请求超时 45 秒，解压后的 XMLTV 限制 192 MiB，央视单批限制 8 MiB。
2. 启动时优先加载批量 XMLTV，再按日批量查询央视网。近六天每轮重查。更早的历史若缺失或不足 12 小时，会尝试回补，最远 30 天。每轮清理 30 个完整历史自然日之前的数据。没有可回溯来源的频道随日常采集逐步积累。
3. 按日期切分跨午夜节目。去掉无效时段、重复和被完全包含的条目，两个节目部分重叠时将前一档截到后一档起点。只在同一来源内部处理这些冲突。
4. **一个频道一天只保留一份真实节目单**。先比较去重后的总覆盖时长。不同源都达到 23 小时，或覆盖相同时，优先选用 `feeds` 中排在前面的来源。同一来源的新数据覆盖不缩水时可更新修正。网络错误、损坏的下载和空响应都不会清空已有记录。来源、覆盖秒数和节目 JSON 全部相同时跳过该记录的写入。同等时长的标题、简介或时段修正仍可生效。
5. 过滤“暂无导播信息”“暂无节目单”“暂无节目信息”“精彩节目”等明确占位标题。整天没有真实记录时，导出临时生成 24 个一小时的“精彩节目”，JSON 的 `placeholder` 为 `true`，`source` 为空。部分覆盖的日期保留真实缺口。覆盖率页按去重后的真实节目时长统计，整分钟向下取整，占位不计入。

## SQLite 空间维护

**新库默认启用增量回收。** 旧库可直接继续使用。若旧库仍为 `NONE`，删除过期数据留下的空闲页会供后续写入复用。需要向操作系统归还多余空间时，按下面的步骤整理一次即可启用增量回收。

首次打开旧库会在开始服务前分批补建 `programme_search` 标题索引，耗时和额外磁盘空间取决于库中节目数量。已完成的批次可在下次启动时复用。索引不保存简介，随节目单变更在同一事务内更新，历史过期时一并删除。`--db-stats` 和 `--vacuum` 不触发补建。

### 查看空间和采集状态

```powershell
.\bin\epg-go-windows-amd64.exe --db-stats
```

- **主库文件大小、WAL 文件大小** 是磁盘上的文件长度。逻辑页面空间等于总页数乘以页面大小，包含尚未从 WAL 写回主库的变更，因此可能与主库文件大小不同。
- **空闲页面空间** 按完整空闲页数计算。已用页面空间包含索引和页内未使用的字节。空闲比例是空闲页数占总页数的百分比，不能精确预测完整整理后的文件大小。
- **上次采集成功** 显示最近一轮至少有一路取得可用节目的采集开始时间，按北京时间记录。即使节目完全相同也会更新。上游全部失败时保留旧值。没有记录时省略此项。覆盖率页的“更新于”显示所选频道和日期范围内最近一次节目单内容或来源变更的时间。

### 自动维护策略

| 项目 | 行为 |
| --- | --- |
| 过期清理 | 每轮采集开始时清理 30 个历史自然日以前的数据，随后让新节目优先复用空闲页 |
| 检查频率 | 每个北京时间自然日首次完成采集时检查一次，重启和多次执行 `--once` 共用库内记录。上游全部失败仍检查，`--offline` 不触发 |
| 回收阈值 | 仅当模式为 `INCREMENTAL`、空闲空间超过 16 MiB 且空闲比例超过 20% 时回收 |
| 单次回收 | 按实际页大小换算，最多释放 4 MiB 的空闲页。下一天仍满足条件才会继续 |
| WAL | 设置 `journal_size_limit` 为 16 MiB。每轮结束若 WAL 仍超过该值，会尝试执行截断检查点 |

16 MiB 是 WAL 的保留目标。大事务期间或被其他读写连接阻挡时，WAL 可以暂时超过该值。增量回收后，主文件实际缩小也可能等到检查点完成。请勿手动删除 `-wal` 或 `-shm` 文件。

### 一次性整理旧库

建议先停止服务并备份数据库，确认有充足的临时磁盘空间。[SQLite VACUUM](https://www.sqlite.org/lang_vacuum.html) 会重建库，最多可能需要相当于原库大小两倍的额外可用空间。整理期间会产生集中读写，适合在空闲时手动执行。

```powershell
.\bin\epg-go-windows-amd64.exe --vacuum
.\bin\epg-go-windows-amd64.exe --db-stats
```

整理会保留已有节目，完成后回收模式应为 `INCREMENTAL`。命令本身不会按日期删除记录。自动回收只分批处理空闲页，不会自动执行完整整理。

两个维护命令都支持 `--db` 或 `-d`，省略时选择工作目录下的 `data/epg.db`。命令不加载频道配置、不采集、不启动 HTTP。指定文件不存在或节目单表结构不匹配时会报错，不创建目录或新库。两个命令不能同时使用，也不能与 `--once`、`--offline` 或 `--print-config` 组合。

## 构建与验证

需要 Go 1.26 或更新版本。无需 C 编译器。仓库根目录执行

```powershell
go test ./...
go vet ./...
.\scripts\build.ps1
```

[构建脚本](scripts/build.ps1) 默认在 `bin/` 下生成三个可执行文件。

| 平台 | 文件名 |
| --- | --- |
| Windows amd64 | `epg-go-windows-amd64.exe` |
| Linux amd64 | `epg-go-linux-amd64` |
| Linux arm64 | `epg-go-linux-arm64` |

可用 `-Targets 'windows/amd64'` 选定目标。需要写入自定义版本号时，运行 `.\scripts\build.ps1 -Version 'dev-test'`。脚本通过 Go 链接参数 `-X main.version=dev-test` 写入版本号。amd64 仍使用 `GOAMD64=v2`，仅支持 v1 的处理器需要另行编译。也可以直接用 Go 工具链交叉构建。

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOAMD64=v2 go build -trimpath -ldflags="-s -w" -o bin/epg-go-windows-amd64.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v2 go build -trimpath -ldflags="-s -w" -o bin/epg-go-linux-amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/epg-go-linux-arm64 .
```

单元测试仅使用本地样本、临时 SQLite 和回环 HTTP，不请求真实上游。可额外用 Node.js 运行 `node --test internal/dashboard/schedule.test.mjs` 验证时区、节目缺口和覆盖率，构建与部署不依赖 Node.js。要检查来源可用性，可对独立库先运行 `--once --db check.db`，再运行 `--offline --db check.db` 检查页面和导出。开发约定见 [AGENTS.md](AGENTS.md)，实施阶段见 [PLAN.md](PLAN.md)。

## GitHub Actions 自动发布

[发布工作流](.github/workflows/release.yml) 先运行 Go 测试、`go vet` 和时间轴测试，再根据标签或提交号生成版本号，调用 `scripts/build.ps1` 写入三个平台的可执行文件。CI 会在 Linux amd64 上运行 `--version` 和 `-v`，任意一项输出与预期不符就停止发布。`latest` 预发布版和正式版均附带三个可执行文件、对应提交的默认频道配置 `channels.yaml` 和 `SHA256SUMS`。发布前会校验三个可执行文件和配置文件的 SHA-256。

| 推送目标 | 发布行为 |
| --- | --- |
| `master` 分支 | 将固定标签 `latest` 指向构建的提交，更新同名预发布版和附件。重跑落后的构建不会回退标签 |
| `v主版本.次版本.修订号`，例如 `v0.1.0` | 使用该标签创建独立的正式 Release，自动生成发布说明。重跑时保留已经发布的版本 |

正式版标签的三段版本号均为数字。其他分支、其他标签和删除事件不会发布。准备好要发布的提交后，可按以下方式创建和推送一个新版本。

```sh
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

固定下载地址使用 `releases/download/latest/文件名`，例如 [Windows amd64](https://github.com/amorphobia/epg-go/releases/download/latest/epg-go-windows-amd64.exe)、[Linux amd64](https://github.com/amorphobia/epg-go/releases/download/latest/epg-go-linux-amd64)、[Linux arm64](https://github.com/amorphobia/epg-go/releases/download/latest/epg-go-linux-arm64)、[channels.yaml](https://github.com/amorphobia/epg-go/releases/download/latest/channels.yaml)。需要固定版本时，把路径中的 `latest` 换为对应的版本号。

工作流使用 GitHub 自带的 `GITHUB_TOKEN`，仅发布任务请求 `contents: write`。仓库规则需允许更新 `latest` 标签及其 Release 附件。若启用了不可变发布，滚动更新会受限。若上传中断，可在 Actions 中重跑该次发布任务。
