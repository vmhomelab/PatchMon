package alerts

import (
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
)

func TestDiskUsageCheck_ExceededHosts(t *testing.T) {
	t.Parallel()
	host := func(id, disks string) db.Host {
		return db.Host{ID: id, Status: "active", DiskDetails: []byte(disks)}
	}
	hosts := []db.Host{
		host("at", `[{"mountpoint":"/","usedPercent":90}]`),
		host("just-over", `[{"mountpoint":"/","usedPercent":20},{"mountpoint":"/var","usedPercent":90.1}]`),
		host("older-agent", `[{"mountpoint":"/","size":"10.00GB (9.50GB used, 0.50GB free, 95.0% used)"}]`),
		host("install-media", `[{"mountpoint":"D:","usedPercent":100,"readOnly":true}]`),
		host("no-data", ``),
	}
	got := exceededHostIDs(hosts, nil, diskUsageCheck.count, 90)
	if len(got) != 2 || got[0] != "just-over" || got[1] != "older-agent" {
		t.Fatalf("exceeded = %v, want [just-over older-agent]", got)
	}
}

func TestDescribeFullVolumes(t *testing.T) {
	t.Parallel()
	vol := func(mount string, percent float64) models.DiskInfo {
		return models.DiskInfo{Name: "/dev/sda1", MountPoint: mount, FreeBytes: 3 << 29, UsedPercent: &percent}
	}
	got := describeFullVolumes([]models.DiskInfo{vol("/", 91), vol("/home", 50), vol("/var", 97.26)}, 90)
	if want := "/var (97.3% used, 1.5 GB free), / (91.0% used, 1.5 GB free)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	many := make([]models.DiskInfo, 7)
	for i := range many {
		many[i] = vol("/", 99)
	}
	got = describeFullVolumes(many, 90)
	if want := ", and 2 more"; len(got) < len(want) || got[len(got)-len(want):] != want {
		t.Errorf("long list = %q, want it to end in %q", got, want)
	}
}
