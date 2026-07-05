package system

import (
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/net"
)

// Stats 是一次快照采集的所有指标，作为 WS 推送和 REST 查询的统一数据结构。
type Stats struct {
	Timestamp int64        `json:"ts"`
	CPU       CPUStats     `json:"cpu"`
	Memory    MemoryStats  `json:"mem"`
	Load      LoadStats    `json:"load"`
	Disks     []DiskStats  `json:"disks"`
	Net       []NetStats   `json:"net"`
	Temps     []TempStats  `json:"temps"`
	Host      HostInfo     `json:"host"`
	Uptime    uint64       `json:"uptime"`
}

type CPUStats struct {
	Usage float64 `json:"usage"` // 百分比 0-100
	Cores int     `json:"cores"`
}

type MemoryStats struct {
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Available   uint64  `json:"available"`
	UsedPercent float64 `json:"used_percent"`
}

type LoadStats struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

type DiskStats struct {
	Device      string  `json:"device"`
	Mount       string  `json:"mount"`
	Fstype      string  `json:"fstype"`
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Free        uint64  `json:"free"`
	UsedPercent float64 `json:"used_percent"`
}

type NetStats struct {
	Name        string `json:"name"`
	BytesSent   uint64 `json:"bytes_sent"`
	BytesRecv   uint64 `json:"bytes_recv"`
	PacketsSent uint64 `json:"packets_sent"`
	PacketsRecv uint64 `json:"packets_recv"`
}

type TempStats struct {
	SensorKey string  `json:"sensor"`
	Temperature float64 `json:"temp"`
}

type HostInfo struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Platform     string `json:"platform"`
	KernelArch   string `json:"kernel_arch"`
	KernelVer    string `json:"kernel_version"`
}

// Collector 采集系统指标。第一次 CPU 百分比需要先采样一次再间隔读取，
// 我们在 Collect 内部处理：用完即弃的百分比采样，间隔由调用方控制（默认 1s）。
type Collector struct {
	prevCPU float64
}

func NewCollector() *Collector {
	c := &Collector{}
	// 预热一次以让下次百分比有效
	if pct, err := cpu.Percent(time.Second, false); err == nil && len(pct) > 0 {
		c.prevCPU = pct[0]
	}
	return c
}

// Collect 采集一次全量快照。
func (c *Collector) Collect() Stats {
	s := Stats{Timestamp: time.Now().Unix()}
	// CPU
	if pct, err := cpu.Percent(0, false); err == nil && len(pct) > 0 {
		s.CPU.Usage = pct[0]
	} else {
		s.CPU.Usage = c.prevCPU
	}
	c.prevCPU = s.CPU.Usage
	if cores, err := cpu.Counts(true); err == nil {
		s.CPU.Cores = cores
	}
	// Memory
	if m, err := mem.VirtualMemory(); err == nil {
		s.Memory.Total = m.Total
		s.Memory.Used = m.Used
		s.Memory.Available = m.Available
		s.Memory.UsedPercent = m.UsedPercent
	}
	// Load
	if l, err := load.Avg(); err == nil {
		s.Load.Load1 = l.Load1
		s.Load.Load5 = l.Load5
		s.Load.Load15 = l.Load15
	}
	// Disks
	if parts, err := disk.Partitions(false); err == nil {
		for _, p := range parts {
			u, err := disk.Usage(p.Mountpoint)
			if err != nil {
				continue
			}
			s.Disks = append(s.Disks, DiskStats{
				Device:      p.Device,
				Mount:       p.Mountpoint,
				Fstype:      p.Fstype,
				Total:       u.Total,
				Used:        u.Used,
				Free:        u.Free,
				UsedPercent: u.UsedPercent,
			})
		}
	}
	// Net
	if io, err := net.IOCounters(true); err == nil {
		for _, n := range io {
			s.Net = append(s.Net, NetStats{
				Name:        n.Name,
				BytesSent:   n.BytesSent,
				BytesRecv:   n.BytesRecv,
				PacketsSent: n.PacketsSent,
				PacketsRecv: n.PacketsRecv,
			})
		}
	}
	// Temps（读 Linux sysfs thermal_zone，ARM 棒子常见路径）
	s.Temps = readThermalZones()
	// Host
	if h, err := host.Info(); err == nil {
		s.Uptime = h.Uptime
		s.Host = HostInfo{
			Hostname:   h.Hostname,
			OS:         h.OS,
			Platform:   h.Platform + " " + h.PlatformVersion,
			KernelArch: h.KernelArch,
			KernelVer:  h.KernelVersion,
		}
	} else {
		s.Host = HostInfo{Hostname: hostname(), OS: runtime.GOOS}
	}
	return s
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}
