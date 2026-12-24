package alerts

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
)

const maxListedVolumes = 5

// diskUsageCheck compares the fullest volume of each host with a percentage.
var diskUsageCheck = thresholdCheck{
	alertType:        "host_disk_usage_exceeded",
	resolvedType:     "host_disk_usage_resolved",
	defaultThreshold: 90,
	count: func(h db.Host, _ db.GetPendingUpdateCountsPerHostRow) int {
		fullest := models.MaxDiskUsage(models.ParseDiskDetails(h.DiskDetails))
		if fullest == nil {
			return 0
		}
		// Rounded up so that 90.1% already counts as above a threshold of 90.
		return int(math.Ceil(*fullest))
	},
	title: func(h string, _ int) string { return fmt.Sprintf("Host %s is low on disk space", h) },
	message: func(host db.Host, h string, _, t int) string {
		return fmt.Sprintf("Host \"%s\" has volumes more than %d%% full: %s.", h, t, describeFullVolumes(models.ParseDiskDetails(host.DiskDetails), t))
	},
	resolvedTitle: func(h string) string { return fmt.Sprintf("Host %s disk space recovered", h) },
	resolvedMessage: func(h string, _, t int) string {
		return fmt.Sprintf("No volume on host \"%s\" is more than %d%% full any more.", h, t)
	},
	resolvedReason: "Disk usage fell below threshold",
}

// describeFullVolumes lists the volumes above threshold, fullest first.
func describeFullVolumes(disks []models.DiskInfo, threshold int) string {
	type volume struct {
		label   string
		percent float64
	}
	var full []volume
	for _, d := range disks {
		p, ok := d.Usage()
		if !ok || p <= float64(threshold) {
			continue
		}
		name := d.MountPoint
		if name == "" {
			name = d.Name
		}
		full = append(full, volume{fmt.Sprintf("%s (%.1f%% used, %.1f GB free)", name, p, float64(d.FreeBytes)/(1<<30)), p})
	}
	slices.SortStableFunc(full, func(a, b volume) int { return cmp.Compare(b.percent, a.percent) })
	labels := make([]string, 0, maxListedVolumes+1)
	for i, v := range full {
		if i == maxListedVolumes {
			labels = append(labels, fmt.Sprintf("and %d more", len(full)-i))
			break
		}
		labels = append(labels, v.label)
	}
	return strings.Join(labels, ", ")
}
