package profile

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/example/autoprof/internal/store"
)

type QueryOptions struct {
	DataDir   string
	PerfPath  string
	At        time.Time
	Before    time.Duration
	After     time.Duration
	OutputDir string
}

type QueryResult struct {
	ReportPath     string
	FlamegraphPath string
	Samples        int
}

type Sample struct {
	MonoNS  int64
	Process string
	PID     int
	Frames  []string // root first, leaf last
}

type timedSample struct {
	WallNS int64
	Sample
}

type stats struct {
	Samples   int
	Stacks    map[string]int64
	Symbols   map[string]int64
	Processes map[string]int64
}

func Query(ctx context.Context, opts QueryOptions) (QueryResult, error) {
	start, end := opts.At.Add(-opts.Before), opts.At.Add(opts.After)
	duration := end.Sub(start)
	baselineStart := start.Add(-duration)
	chunks, err := store.List(opts.DataDir)
	if err != nil {
		return QueryResult{}, err
	}
	var selected []store.Chunk
	for _, chunk := range chunks {
		if chunk.Overlaps(baselineStart, end) {
			selected = append(selected, chunk)
		}
	}
	if len(selected) == 0 {
		return QueryResult{}, fmt.Errorf("no profile data overlaps %s to %s", baselineStart.Format(time.RFC3339), end.Format(time.RFC3339))
	}
	var all []timedSample
	for _, chunk := range selected {
		samples, err := runPerfScript(ctx, opts.PerfPath, filepath.Join(opts.DataDir, chunk.PerfFile))
		if err != nil {
			return QueryResult{}, fmt.Errorf("decode %s: %w", chunk.PerfFile, err)
		}
		for _, sample := range samples {
			wall := chunk.StartUnixNS + sample.MonoNS - chunk.StartMonoNS
			if wall >= baselineStart.UnixNano() && wall < end.UnixNano() {
				all = append(all, timedSample{WallNS: wall, Sample: sample})
			}
		}
	}
	target := newStats()
	baseline := newStats()
	for _, sample := range all {
		switch {
		case sample.WallNS >= start.UnixNano() && sample.WallNS < end.UnixNano():
			target.add(sample.Sample)
		case sample.WallNS >= baselineStart.UnixNano() && sample.WallNS < start.UnixNano():
			baseline.add(sample.Sample)
		}
	}
	if target.Samples == 0 {
		return QueryResult{}, errors.New("profile files exist, but the requested target window contains no stack samples")
	}
	if err := os.MkdirAll(opts.OutputDir, 0o750); err != nil {
		return QueryResult{}, err
	}
	foldedPath := filepath.Join(opts.OutputDir, "stacks.folded")
	if err := writeFolded(foldedPath, target.Stacks); err != nil {
		return QueryResult{}, err
	}
	flamePath := filepath.Join(opts.OutputDir, "flamegraph.svg")
	if err := writeFlamegraph(flamePath, target.Stacks, fmt.Sprintf("CPU profile %s — %s", start.Format(time.RFC3339), end.Format(time.RFC3339))); err != nil {
		return QueryResult{}, err
	}
	reportPath := filepath.Join(opts.OutputDir, "analysis.md")
	if err := writeReport(reportPath, target, baseline, selected, start, end, baselineStart); err != nil {
		return QueryResult{}, err
	}
	return QueryResult{ReportPath: reportPath, FlamegraphPath: flamePath, Samples: target.Samples}, nil
}

func runPerfScript(ctx context.Context, perfPath, dataPath string) ([]Sample, error) {
	cmd := exec.CommandContext(ctx, perfPath, "script", "--ns", "-i", dataPath)
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("perf script failed: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, err
	}
	return ParsePerfScript(strings.NewReader(string(output)))
}

var headerPattern = regexp.MustCompile(`^\s*(.*?)\s+(\d+)(?:/\d+)?\s+\[\d+\]\s+(\d+\.\d+):`)
var offsetPattern = regexp.MustCompile(`\+0x[0-9a-fA-F]+$`)

func ParsePerfScript(reader io.Reader) ([]Sample, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var samples []Sample
	var current *Sample
	flush := func() {
		if current != nil && len(current.Frames) > 0 {
			reverse(current.Frames)
			samples = append(samples, *current)
		}
		current = nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if match := headerPattern.FindStringSubmatch(line); match != nil {
			flush()
			seconds, err := strconv.ParseFloat(match[3], 64)
			if err != nil {
				return nil, err
			}
			pid, _ := strconv.Atoi(match[2])
			current = &Sample{MonoNS: int64(math.Round(seconds * 1e9)), Process: strings.TrimSpace(match[1]), PID: pid}
			continue
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if current == nil || line[0] != ' ' && line[0] != '\t' {
			continue
		}
		if frame := parseFrame(line); frame != "" {
			current.Frames = append(current.Frames, frame)
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return samples, nil
}

func parseFrame(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
	if index := strings.LastIndex(rest, " ("); index >= 0 {
		rest = rest[:index]
	}
	rest = strings.TrimSpace(offsetPattern.ReplaceAllString(rest, ""))
	return sanitizeFrame(rest)
}

func sanitizeFrame(frame string) string {
	frame = strings.ReplaceAll(frame, ";", ":")
	if frame == "" {
		return "[unknown]"
	}
	return frame
}

func reverse(values []string) {
	for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
		values[left], values[right] = values[right], values[left]
	}
}

func newStats() stats {
	return stats{Stacks: map[string]int64{}, Symbols: map[string]int64{}, Processes: map[string]int64{}}
}

func (s *stats) add(sample Sample) {
	if len(sample.Frames) == 0 {
		return
	}
	process := fmt.Sprintf("%s[%d]", sanitizeFrame(sample.Process), sample.PID)
	stack := process + ";" + strings.Join(sample.Frames, ";")
	s.Stacks[stack]++
	s.Processes[process]++
	seen := make(map[string]bool, len(sample.Frames))
	for _, frame := range sample.Frames {
		if !seen[frame] {
			s.Symbols[frame]++
			seen[frame] = true
		}
	}
	s.Samples++
}

type pair struct {
	Name  string
	Count int64
}

func top(values map[string]int64, limit int) []pair {
	items := make([]pair, 0, len(values))
	for name, count := range values {
		items = append(items, pair{name, count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count == items[j].Count {
			return items[i].Name < items[j].Name
		}
		return items[i].Count > items[j].Count
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func writeFolded(path string, stacks map[string]int64) error {
	keys := make([]string, 0, len(stacks))
	for stack := range stacks {
		keys = append(keys, stack)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, stack := range keys {
		fmt.Fprintf(&out, "%s %d\n", stack, stacks[stack])
	}
	return os.WriteFile(path, []byte(out.String()), 0o640)
}

func writeReport(path string, target, baseline stats, chunks []store.Chunk, start, end, baselineStart time.Time) error {
	var out strings.Builder
	fmt.Fprintf(&out, "# CPU Profiling 根因分析报告\n\n")
	fmt.Fprintf(&out, "- 目标窗口：%s — %s\n", start.Format(time.RFC3339), end.Format(time.RFC3339))
	fmt.Fprintf(&out, "- 基线窗口：%s — %s（紧邻目标窗口的等长区间）\n", baselineStart.Format(time.RFC3339), start.Format(time.RFC3339))
	fmt.Fprintf(&out, "- 目标样本：%d；基线样本：%d；涉及数据切片：%d\n\n", target.Samples, baseline.Samples, len(chunks))
	fmt.Fprintf(&out, "## 结论摘要\n\n")
	deltas := rankedDeltas(target, baseline, 8)
	if len(deltas) == 0 {
		fmt.Fprintf(&out, "没有足够的符号级差异来归因。请结合 CPU 监控、请求日志与更长窗口复核。\n\n")
	} else {
		best := deltas[0]
		fmt.Fprintf(&out, "最显著的新增热点是 `%s`：目标窗口占比 %.2f%%，基线占比 %.2f%%。这是首要排查候选，不应仅凭采样栈视为已证明的业务根因。\n\n", best.Name, best.TargetPct, best.BasePct)
	}
	fmt.Fprintf(&out, "## 进程占比\n\n| 进程 | 样本 | 占比 |\n|---|---:|---:|\n")
	for _, item := range top(target.Processes, 10) {
		fmt.Fprintf(&out, "| `%s` | %d | %.2f%% |\n", markdownCell(item.Name), item.Count, percentage(item.Count, target.Samples))
	}
	fmt.Fprintf(&out, "\n## 热点符号（inclusive）\n\n| 符号 | 样本 | 占比 |\n|---|---:|---:|\n")
	for _, item := range top(target.Symbols, 15) {
		fmt.Fprintf(&out, "| `%s` | %d | %.2f%% |\n", markdownCell(item.Name), item.Count, percentage(item.Count, target.Samples))
	}
	fmt.Fprintf(&out, "\n## 相对基线增长\n\n| 符号 | 目标占比 | 基线占比 | 增量 |\n|---|---:|---:|---:|\n")
	for _, item := range deltas {
		fmt.Fprintf(&out, "| `%s` | %.2f%% | %.2f%% | %+.2f pp |\n", markdownCell(item.Name), item.TargetPct, item.BasePct, item.Delta)
	}
	fmt.Fprintf(&out, "\n## 故障模式证据\n\n")
	evidence := classify(target)
	if len(evidence) == 0 {
		fmt.Fprintf(&out, "未命中锁竞争、调度、内存分配或 I/O 等常见模式的符号特征。\n")
	} else {
		for _, line := range evidence {
			fmt.Fprintf(&out, "- %s\n", line)
		}
	}
	fmt.Fprintf(&out, "\n## 使用边界\n\n本报告依据 CPU 栈采样生成。它能定位 CPU 时间集中在哪里，但不能单独证明外部依赖、业务输入或因果链；应以火焰图宽度、监控曲线和同时间段日志交叉验证。`[unknown]` 占比高时，应安装调试符号并确保应用保留 frame pointer 或具备可用的 DWARF/unwind 信息。\n")
	return os.WriteFile(path, []byte(out.String()), 0o640)
}

type delta struct {
	Name                      string
	TargetPct, BasePct, Delta float64
}

func rankedDeltas(target, baseline stats, limit int) []delta {
	items := make([]delta, 0, len(target.Symbols))
	for name, count := range target.Symbols {
		t := percentage(count, target.Samples)
		b := percentage(baseline.Symbols[name], baseline.Samples)
		if t >= 0.5 && t-b > 0 {
			items = append(items, delta{name, t, b, t - b})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Delta > items[j].Delta })
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func percentage(count int64, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(count) * 100 / float64(total)
}

func markdownCell(value string) string { return strings.ReplaceAll(value, "|", "\\|") }

func classify(s stats) []string {
	patterns := []struct {
		label string
		terms []string
	}{
		{"锁竞争/同步等待", []string{"futex", "mutex", "sem_wait", "spin_lock"}},
		{"调度器压力", []string{"schedule", "sched_", "context_switch", "finish_task_switch"}},
		{"内存分配或回收", []string{"malloc", "free", "alloc", "gc", "page_fault"}},
		{"内核网络处理", []string{"tcp_", "ip_", "net_rx", "sock_"}},
		{"块设备或文件 I/O", []string{"read", "write", "io_", "blk_", "ext4_", "xfs_"}},
	}
	var result []string
	for _, p := range patterns {
		var count int64
		for symbol, n := range s.Symbols {
			lower := strings.ToLower(symbol)
			for _, term := range p.terms {
				if strings.Contains(lower, term) {
					count += n
					break
				}
			}
		}
		if pct := percentage(count, s.Samples); pct >= 1 {
			result = append(result, fmt.Sprintf("%s相关符号覆盖约 %.2f%% 的样本；展开火焰图确认具体调用路径。", p.label, pct))
		}
	}
	return result
}

type flameNode struct {
	Name     string
	Value    int64
	Children map[string]*flameNode
}

func writeFlamegraph(path string, stacks map[string]int64, title string) error {
	root := &flameNode{Name: "all", Children: map[string]*flameNode{}}
	maxDepth := 0
	for stack, count := range stacks {
		parts := strings.Split(stack, ";")
		if len(parts) > maxDepth {
			maxDepth = len(parts)
		}
		root.Value += count
		node := root
		for _, part := range parts {
			child := node.Children[part]
			if child == nil {
				child = &flameNode{Name: part, Children: map[string]*flameNode{}}
				node.Children[part] = child
			}
			child.Value += count
			node = child
		}
	}
	if root.Value == 0 {
		return errors.New("cannot render an empty flamegraph")
	}
	const width, frameHeight, top = 1200.0, 18.0, 46.0
	height := top + float64(maxDepth+1)*frameHeight + 24
	var out strings.Builder
	fmt.Fprintf(&out, `<?xml version="1.0" standalone="no"?><svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f"><style>text{font-family:monospace;font-size:11px;pointer-events:none}.title{font-family:sans-serif;font-size:16px}.f:hover{stroke:#000;stroke-width:1}</style><rect width="100%%" height="100%%" fill="#fff"/><text class="title" x="10" y="24">%s</text>`, width, height, width, height, html.EscapeString(title))
	drawChildren(&out, root, 0, width, 0, root.Value, top, frameHeight)
	out.WriteString("</svg>\n")
	return os.WriteFile(path, []byte(out.String()), 0o640)
}

func drawChildren(out *strings.Builder, node *flameNode, x, parentWidth float64, depth int, total int64, top, frameHeight float64) {
	children := make([]*flameNode, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, child)
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Name < children[j].Name })
	cursor := x
	for _, child := range children {
		w := parentWidth * float64(child.Value) / float64(node.Value)
		y := top + float64(depth)*frameHeight
		color := flameColor(child.Name)
		label := child.Name
		maxChars := int(w/7) - 1
		if maxChars < 1 {
			label = ""
		} else if len([]rune(label)) > maxChars {
			label = string([]rune(label)[:maxChars])
		}
		fmt.Fprintf(out, `<g class="f"><title>%s (%d samples, %.2f%%)</title><rect x="%.2f" y="%.2f" width="%.2f" height="17" fill="%s"/><text x="%.2f" y="%.2f">%s</text></g>`, html.EscapeString(child.Name), child.Value, float64(child.Value)*100/float64(total), cursor, y, math.Max(w-0.2, 0), color, cursor+3, y+12, html.EscapeString(label))
		if len(child.Children) > 0 {
			drawChildren(out, child, cursor, w, depth+1, total, top, frameHeight)
		}
		cursor += w
	}
}

func flameColor(name string) string {
	var hash uint32 = 2166136261
	for _, b := range []byte(name) {
		hash ^= uint32(b)
		hash *= 16777619
	}
	return fmt.Sprintf("#%02x%02x%02x", 220+hash%35, 70+(hash>>8)%100, 35+(hash>>16)%55)
}
