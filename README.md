# Auto Profiling Skill

这是一个可直接安装到 Codex 的 Skill。用户把整个目录放进 Codex 的 `skills` 目录后，只需在任意工作区输入自然语言提示词，Codex 就会自动检查目标 Linux、部署持续 CPU Profiling、查询历史事故时间并把火焰图和分析报告写回当前工作区。

用户不需要进入本项目目录运行 Go 代码，也不需要手工拼接 `perf` 命令。仓库中的 Go 源码只是 Skill 内部使用的确定性采集引擎。

## 安装 Skill

假设本项目位于 `/path/to/auto-profiling-skill`：

```bash
mkdir -p "${CODEX_HOME:-$HOME/.codex}/skills"
cp -R /path/to/auto-profiling-skill \
  "${CODEX_HOME:-$HOME/.codex}/skills/auto-profiling-skill"
```

目录必须保持如下层级：

```text
~/.codex/skills/auto-profiling-skill/
├── SKILL.md
├── agents/openai.yaml
├── scripts/install.sh
├── packaging/autoprof.service
├── references/operations.md
├── cmd/
├── internal/
└── go.mod
```

安装后重新启动 Codex 会话，使 Skill 被发现。可以显式输入 `$auto-profiling-skill`，也可以直接描述 CPU 持续监控、历史 CPU 飙升、火焰图等需求，由 Skill 描述自动触发。

如果目标是远程 Linux，应先在 Codex 中建立可用的 SSH/远程连接，并在提示词中说明目标服务器。采集端必须是 Linux；macOS 和 Windows 工作区可以发起远程操作和接收报告，但不能在本机采集 Linux `perf` 数据。

## 直接使用

### 开启持续监控

在任意工作区输入：

```text
使用 $auto-profiling-skill，在这台 Linux 上开启全天 CPU Profiling。
保留 7 天，最多使用 20GiB，采样频率 99Hz。请直接完成部署并验证状态。
```

远程服务器示例：

```text
使用 $auto-profiling-skill，在已连接的 production-api-01 上部署持续 CPU Profiling，
数据保留 3 天、上限 50GiB。完成后告诉我采集是否正常。
```

Codex 会自动完成：

1. 判断本机或远程目标是否为 Linux。
2. 检查 `perf`、内核权限、磁盘、systemd 和既有安装。
3. 在需要安装软件、写系统目录或启动服务时发起权限审批。
4. 从 Skill 自身目录构建内部采集引擎，而不是要求用户切换目录操作源码。
5. 安装并启动 systemd 服务。
6. 验证服务、最新采样切片、日志和保留状态。

默认配置为 60 秒切片、99 Hz、保留 7 天、最多 20 GiB，数据位于 `/var/lib/autoprof`。提示词给出的值优先。

### 查询历史故障

在需要保存报告的工作区输入：

```text
使用 $auto-profiling-skill，分析 production-api-01 在
2026-06-24T03:17:00+08:00 的 CPU 飙升，查询前后各 5 分钟，
生成火焰图和根因分析到当前工作区。
```

Codex 会执行查询、读取结果，并在当前工作区创建：

```text
autoprof-reports/<事故时间>/
├── analysis.md
├── flamegraph.svg
└── stacks.folded
```

最终回复会链接这些文件，并总结：

- CPU 样本占比最高的进程；
- 火焰图中最宽的关键调用路径；
- 相对事故前等长基线增长最大的符号；
- 锁竞争、调度、内存、网络或 I/O 等候选证据；
- 数据覆盖、符号质量和结论置信度限制。

时间应尽量使用带时区偏移的 RFC3339，例如 `2026-06-24T03:17:00+08:00`。只提供“凌晨 3:17”且目标时区不明确时，Codex 会要求确认时区，避免查询错误区间。

### 检查运行状态

```text
使用 $auto-profiling-skill 检查 production-api-01 的持续采集是否健康，
包括服务状态、最新切片、保留覆盖、磁盘和最近错误。
```

状态检查不只判断 systemd 是否为 `active`，还会核对最新切片时间、最早/最晚数据、磁盘余量和近期采集错误。

### 修改配置

```text
使用 $auto-profiling-skill，把 production-api-01 的采样频率改成 49Hz，
保留时间改成 14 天，磁盘上限仍为 20GiB。直接修改并验证重启后的状态。
```

### 停止或卸载

```text
使用 $auto-profiling-skill 停止 production-api-01 的 CPU 持续采集，保留历史数据。
```

```text
使用 $auto-profiling-skill 卸载 production-api-01 上的采集服务和程序，
但保留 /var/lib/autoprof 中的历史数据。
```

停止操作默认保留程序、配置和数据；卸载默认保留历史采样。只有用户明确要求并确认丢失故障证据时，Codex 才应删除采样数据。

## 权限与安全边界

持续系统级 CPU Profiling 通常需要 root 或 `CAP_PERFMON` 等能力。Skill 可以自动执行工作流，但不会绕过 Codex 和操作系统的授权机制：

- 只读检查会直接执行。
- 安装依赖、写入 `/usr/local` 或 `/etc/systemd`、启动/停止服务时会请求批准。
- 不会因为通用教程建议而直接调低 `kernel.perf_event_paranoid`、`kernel.kptr_restrict` 或关闭安全机制。
- 只有实际权限错误证明有需要时，才会解释并请求最小变更。
- 仅询问 Skill 功能、要求方案或查看项目时，不会启动真实采集。

## 执行设计

### Skill 目录与工作区分离

Skill 可能安装在 `~/.codex/skills/auto-profiling-skill`，用户工作区可能是任意业务项目。`SKILL.md` 明确要求 Codex：

- 从 Skill 安装目录读取安装脚本、systemd 模板和内部实现；
- 不假设当前目录就是 Skill 目录；
- 不把运行时数据写入 Skill 目录；
- 把事故报告写入当前工作区的 `autoprof-reports/`。

因此用户可以在业务仓库中直接发出提示词，不需要先 `cd` 到 Skill 目录。

### 持续采集

内部引擎通过 `perf record` 生成短时间切片。每个切片包含 `.perf.data` 和原子写入的 JSON 元数据，并记录墙钟与 Linux `CLOCK_MONOTONIC` 锚点。查询时将样本映射回真实时间，而不是粗略返回相邻的整个文件。

守护进程使用单实例文件锁；以 `.tmp` 写入采样文件，完成后原子重命名；启动时清理崩溃遗留；采集失败后自动重试。保留策略同时限制最长时间和最大字节数，优先删除最旧的完整切片。

### 事故分析

查询窗口由事故时间前后范围组成，并自动选取其前方紧邻的等长区间作为基线。输出包括：

- 自包含 SVG 火焰图；
- 可供其他工具复用的 folded stacks；
- 目标窗口与基线的进程、inclusive 符号和占比增长分析。

CPU 栈能回答“CPU 时间集中在哪些调用路径”，但不能单独证明流量、外部依赖或业务因果。Skill 要求 Codex 将结果表述为证据排序后的根因候选，并在可能时与监控、日志和发布事件交叉验证。

## 目标环境要求

- 采集目标为 Linux，并具有与运行内核兼容的 `perf`。
- 首次构建内部引擎需要 Go 1.22 或更新版本；缺失时 Codex 会在安装前申请批准。
- 应用保留 frame pointer 或提供可用的 DWARF/unwind 信息；否则可能出现 `[unknown]`。
- 生产环境应根据实测磁盘增长率选择容量，持续采样通常建议 49–199 Hz。

`perf.data` 的跨内核、跨 `perf` 版本兼容性有限。远程查询默认在采集主机完成，只把 `analysis.md`、`flamegraph.svg` 和 `stacks.folded` 复制回当前工作区，避免无必要地传输原始性能数据。

## 项目维护者验收

下面的检查不会启动 `perf` 或真实系统采样：

```bash
gofmt -w cmd internal
go test ./...
GOOS=linux GOARCH=amd64 go build ./cmd/autoprof
python3 /path/to/skill-creator/scripts/quick_validate.py .
```

真实部署验证必须由用户通过提示词明确授权，并在目标 Linux 上执行。
