package hardware

import (
	"context"
	"os"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/sirupsen/logrus"
)

func TestGetDiskDetails_ReportsTheSystemDrive(t *testing.T) {
	partitions, err := disk.PartitionsWithContext(context.Background(), false)
	t.Logf("gopsutil: %v, error: %v", partitions, err)
	drives, err := fixedDrives()
	t.Logf("fixed drives: %v, error: %v", drives, err)

	system := os.Getenv("SystemDrive")
	found := 0
	for _, d := range New(logrus.New()).getDiskDetails() {
		t.Logf("%+v", d)
		if d.MountPoint == system {
			found++
			if d.TotalBytes == 0 || d.UsedPercent <= 0 || d.UsedPercent > 100 || d.ReadOnly {
				t.Errorf("implausible system drive: %+v", d)
			}
		}
	}
	if found != 1 {
		t.Errorf("%s is listed %d times, want once", system, found)
	}
}
