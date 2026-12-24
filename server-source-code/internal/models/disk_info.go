package models

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// DiskInfo mirrors the agent's DiskInfo wire shape. Older agents send
// only Name, Size and MountPoint; ParseDiskDetails fills in the rest for them.
type DiskInfo struct {
	Name        string   `json:"name"`
	Size        string   `json:"size"`
	MountPoint  string   `json:"mountpoint"`
	TotalBytes  uint64   `json:"totalBytes,omitempty"`
	UsedBytes   uint64   `json:"usedBytes,omitempty"`
	FreeBytes   uint64   `json:"freeBytes,omitempty"`
	UsedPercent *float64 `json:"usedPercent,omitempty"`
	ReadOnly    bool     `json:"readOnly,omitempty"`
}

// legacyDiskSizeRe matches the summary built by the agent, for example
// "50.00GB (45.00GB used, 5.00GB free, 90.0% used)".
var legacyDiskSizeRe = regexp.MustCompile(`^([\d.]+)GB \(([\d.]+)GB used, ([\d.]+)GB free, ([\d.]+)% used\)$`)

// ParseDiskDetails decodes a hosts.disk_details value. It returns nil when the
// value is empty or not a list of disks.
func ParseDiskDetails(raw []byte) []DiskInfo {
	var disks []DiskInfo
	if len(raw) == 0 || json.Unmarshal(raw, &disks) != nil {
		return nil
	}
	for i := range disks {
		disks[i].fillLegacy()
	}
	return disks
}

func (d *DiskInfo) fillLegacy() {
	if d.UsedPercent != nil {
		return
	}
	m := legacyDiskSizeRe.FindStringSubmatch(d.Size)
	if m == nil {
		return
	}
	var v [4]float64
	for i := range v {
		f, err := strconv.ParseFloat(m[i+1], 64)
		if err != nil {
			return
		}
		v[i] = f
	}
	const gib = 1 << 30
	d.TotalBytes, d.UsedBytes, d.FreeBytes = uint64(v[0]*gib), uint64(v[1]*gib), uint64(v[2]*gib)
	d.UsedPercent = &v[3]
	// Old agents do not report the mount mode, but optical and loop devices are always full.
	d.ReadOnly = strings.HasPrefix(d.Name, "/dev/sr") || strings.HasPrefix(d.Name, "/dev/loop")
}

// Usage returns how full the volume is in percent. ok is false when it is
// unknown or when the volume cannot fill up because it is read-only.
func (d DiskInfo) Usage() (percent float64, ok bool) {
	if d.UsedPercent == nil || d.ReadOnly {
		return 0, false
	}
	return *d.UsedPercent, true
}

// MaxDiskUsage returns the usage of the fullest volume, or nil when none is known.
func MaxDiskUsage(disks []DiskInfo) *float64 {
	var fullest *float64
	for _, d := range disks {
		if p, ok := d.Usage(); ok && (fullest == nil || p > *fullest) {
			fullest = &p
		}
	}
	return fullest
}
