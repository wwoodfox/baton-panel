package system

import (
	"testing"

	"github.com/shirou/gopsutil/v3/disk"
)

func TestCollectDisksIncludesJFFSFromAllPartitions(t *testing.T) {
	var calls []bool
	partitions := func(all bool) ([]disk.PartitionStat, error) {
		calls = append(calls, all)
		if all {
			return []disk.PartitionStat{
				{Device: "/dev/root", Mountpoint: "/", Fstype: "squashfs"},
				{Device: "/dev/mtdblock/5", Mountpoint: "/jffs", Fstype: "jffs2"},
			}, nil
		}
		return []disk.PartitionStat{{Device: "/dev/root", Mountpoint: "/", Fstype: "squashfs"}}, nil
	}
	usage := func(mount string) (*disk.UsageStat, error) {
		if mount == "/jffs" {
			return &disk.UsageStat{Total: 48, Used: 19, Free: 29, UsedPercent: 39.6}, nil
		}
		return &disk.UsageStat{Total: 27, Used: 27, UsedPercent: 100}, nil
	}

	stats := collectDisks(partitions, usage)
	if len(calls) != 2 || calls[0] || !calls[1] {
		t.Fatalf("partition calls = %v, want [false true]", calls)
	}
	if len(stats) != 2 {
		t.Fatalf("disk count = %d, want 2", len(stats))
	}
	jffs := stats[1]
	if jffs.Mount != "/jffs" || jffs.Device != "/dev/mtdblock/5" || jffs.Fstype != "jffs2" || jffs.Total != 48 || jffs.Used != 19 {
		t.Fatalf("jffs stat = %+v", jffs)
	}
}
