package sysmonitor

import (
	"context"
	"sort"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/process"
)

type Snapshot struct {
	CPUPercent    float64   `json:"cpu_percent"`
	MemPercent    float64   `json:"mem_percent"`
	MemUsedGB     float64   `json:"mem_used_gb"`
	MemTotalGB    float64   `json:"mem_total_gb"`
	DiskPercent   float64   `json:"disk_percent"`
	DiskUsedGB    float64   `json:"disk_used_gb"`
	DiskTotalGB   float64   `json:"disk_total_gb"`
	UptimeSeconds uint64    `json:"uptime_seconds"`
	Timestamp     time.Time `json:"timestamp"`
}

type Process struct {
	PID        int32   `json:"pid"`
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpu_percent"`
	MemMB      float32 `json:"mem_mb"`
}

type Monitor struct{}

func New() *Monitor { return &Monitor{} }

func (m *Monitor) Snapshot(ctx context.Context) (*Snapshot, error) {
	cpuPcts, err := cpu.PercentWithContext(ctx, 200*time.Millisecond, false)
	if err != nil {
		return nil, err
	}
	cpuPct := 0.0
	if len(cpuPcts) > 0 {
		cpuPct = cpuPcts[0]
	}

	memStat, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, err
	}

	diskStat, err := disk.UsageWithContext(ctx, "/")
	if err != nil {
		return nil, err
	}

	uptime, _ := host.UptimeWithContext(ctx)

	const gb = 1 << 30
	return &Snapshot{
		CPUPercent:    cpuPct,
		MemPercent:    memStat.UsedPercent,
		MemUsedGB:     float64(memStat.Used) / gb,
		MemTotalGB:    float64(memStat.Total) / gb,
		DiskPercent:   diskStat.UsedPercent,
		DiskUsedGB:    float64(diskStat.Used) / gb,
		DiskTotalGB:   float64(diskStat.Total) / gb,
		UptimeSeconds: uptime,
		Timestamp:     time.Now(),
	}, nil
}

func (m *Monitor) TopProcesses(ctx context.Context, n int) ([]Process, error) {
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	type scored struct {
		p   Process
		cpu float64
	}
	var candidates []scored
	for _, p := range procs {
		name, _ := p.NameWithContext(ctx)
		if name == "" {
			continue
		}
		cpuPct, _ := p.CPUPercentWithContext(ctx)
		memInfo, _ := p.MemoryInfoWithContext(ctx)
		var memMB float32
		if memInfo != nil {
			memMB = float32(memInfo.RSS) / (1 << 20)
		}
		candidates = append(candidates, scored{
			p: Process{
				PID:        p.Pid,
				Name:       name,
				CPUPercent: cpuPct,
				MemMB:      memMB,
			},
			cpu: cpuPct,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].cpu > candidates[j].cpu
	})

	if n > len(candidates) {
		n = len(candidates)
	}
	result := make([]Process, n)
	for i := 0; i < n; i++ {
		result[i] = candidates[i].p
	}
	return result, nil
}
