// Package hardware provides hardware information and detection functionality
package hardware

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/sirupsen/logrus"

	"patchmon-agent/internal/constants"
	"patchmon-agent/pkg/models"
)

// Manager handles hardware information collection
type Manager struct {
	logger *logrus.Logger
}

// New creates a new hardware manager
func New(logger *logrus.Logger) *Manager {
	return &Manager{
		logger: logger,
	}
}

// GetHardwareInfo collects hardware information
func (m *Manager) GetHardwareInfo() models.HardwareInfo {
	info := models.HardwareInfo{
		CPUModel:     m.getCPUModel(),
		CPUCores:     m.getCPUCores(),
		RAMInstalled: m.getRAMSize(),
		SwapSize:     m.getSwapSize(),
		DiskDetails:  m.getDiskDetails(),
	}

	m.logger.WithFields(logrus.Fields{
		"cpu":   info.CPUModel,
		"cores": info.CPUCores,
		"ram":   fmt.Sprintf("%.2fGB", info.RAMInstalled),
		"swap":  fmt.Sprintf("%.2fGB", info.SwapSize),
		"disks": len(info.DiskDetails),
	}).Debug("Collected CPU, memory, and disk information")

	return info
}

// getCPUModel gets the CPU model name
func (m *Manager) getCPUModel() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	info, err := cpu.InfoWithContext(ctx)
	if err != nil {
		m.logger.WithError(err).Warn("Failed to get CPU info")
		return constants.ErrUnknownValue
	}

	if len(info) > 0 {
		return info[0].ModelName
	}

	return constants.ErrUnknownValue
}

// getCPUCores gets the number of CPU cores
func (m *Manager) getCPUCores() int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cores, err := cpu.CountsWithContext(ctx, true) // true for logical cores
	if err != nil {
		m.logger.WithError(err).Warn("Failed to get CPU core count")
		return 0
	}

	return cores
}

// getRAMSize gets the total RAM size in GB
func (m *Manager) getRAMSize() float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	memInfo, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		m.logger.WithError(err).Warn("Failed to get memory info")
		return 0
	}

	// Convert bytes to GB
	return float64(memInfo.Total) / (1024 * 1024 * 1024)
}

// getSwapSize gets the total swap size in GB
func (m *Manager) getSwapSize() float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	swapInfo, err := mem.SwapMemoryWithContext(ctx)
	if err != nil {
		m.logger.WithError(err).Warn("Failed to get swap info")
		return 0
	}

	// Convert bytes to GB
	return float64(swapInfo.Total) / (1024 * 1024 * 1024)
}

// kubelet mounts every CSI volume twice, at the driver's stable globalmount and
// again under each consuming pod; dropping the pod path keeps one entry per volume.
func isPodVolumeMount(mountpoint string) bool {
	return strings.Contains(mountpoint, "/volumes/kubernetes.io~")
}

func newDiskInfo(partition disk.PartitionStat, usage *disk.UsageStat) models.DiskInfo {
	return models.DiskInfo{
		Name: partition.Device,
		Size: fmt.Sprintf("%.2fGB (%.2fGB used, %.2fGB free, %.1f%% used)",
			float64(usage.Total)/(1024*1024*1024),
			float64(usage.Used)/(1024*1024*1024),
			float64(usage.Free)/(1024*1024*1024),
			usage.UsedPercent),
		MountPoint:  partition.Mountpoint,
		TotalBytes:  usage.Total,
		UsedBytes:   usage.Used,
		FreeBytes:   usage.Free,
		UsedPercent: usage.UsedPercent,
		ReadOnly:    slices.Contains(partition.Opts, "ro"),
	}
}

// mergePartitions adds the partitions that fixed does not list yet. A drive without
// a medium comes without a mount point and is left out.
func mergePartitions(fixed, partitions []disk.PartitionStat) []disk.PartitionStat {
	merged := slices.Clone(fixed)
	for _, p := range partitions {
		known := slices.ContainsFunc(fixed, func(f disk.PartitionStat) bool { return f.Mountpoint == p.Mountpoint })
		if p.Mountpoint != "" && !known {
			merged = append(merged, p)
		}
	}
	return merged
}

// getDiskDetails gets disk information
func (m *Manager) getDiskDetails() []models.DiskInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	fixed, err := fixedDrives()
	if err != nil {
		m.logger.WithError(err).Warn("Failed to get the local drives")
	}
	partitions, err := disk.PartitionsWithContext(ctx, false) // false for physical devices only
	if err != nil {
		// The error can cover a single drive, so keep what was found.
		m.logger.WithError(err).Warn("Failed to get all disk partitions")
	}
	partitions = mergePartitions(fixed, partitions)

	// Use non-nil slice so JSON encodes as [] instead of null when no disks are found
	// (e.g. overlay root, all partitions filtered, or Usage fails on all)
	disks := make([]models.DiskInfo, 0)

	for _, partition := range partitions {
		// Skip special filesystems
		if partition.Fstype == "tmpfs" || partition.Fstype == "devtmpfs" ||
			partition.Fstype == "proc" || partition.Fstype == "sysfs" ||
			partition.Fstype == "devpts" || partition.Fstype == "squashfs" {
			continue
		}

		if isPodVolumeMount(partition.Mountpoint) {
			continue
		}

		usage, err := disk.UsageWithContext(ctx, usagePath(partition.Mountpoint))
		if err != nil {
			m.logger.WithError(err).WithField("mountpoint", partition.Mountpoint).Warn("Failed to get disk usage")
			continue
		}

		// A volume without a size has no percentage either: on Windows it is NaN,
		// which JSON cannot carry, so the whole report would fail.
		if usage.Total == 0 {
			continue
		}

		disks = append(disks, newDiskInfo(partition, usage))
	}

	return disks
}
