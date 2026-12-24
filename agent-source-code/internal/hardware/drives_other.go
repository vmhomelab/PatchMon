//go:build !windows

package hardware

import "github.com/shirou/gopsutil/v4/disk"

func fixedDrives() ([]disk.PartitionStat, error) { return nil, nil }

func usagePath(mountpoint string) string { return mountpoint }
