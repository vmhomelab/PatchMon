package models

import "testing"

func TestParseDiskDetails(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		raw     string
		disks   int
		fullest float64 // -1: unknown
	}{
		{"current agent", `[{"name":"/dev/sda1","size":"x","mountpoint":"/","totalBytes":100,"usedBytes":91,"freeBytes":9,"usedPercent":91.2},{"name":"/dev/sda2","mountpoint":"/var","usedPercent":40}]`, 2, 91.2},
		{"older agent", `[{"name":"/dev/sda1","size":"50.00GB (45.00GB used, 5.00GB free, 90.0% used)","mountpoint":"/"}]`, 1, 90},
		{"empty volume counts as known", `[{"name":"/dev/sda1","mountpoint":"/","usedPercent":0}]`, 1, 0},
		{"read-only volumes are ignored", `[{"name":"D:","mountpoint":"D:","usedPercent":100,"readOnly":true},{"name":"C:","mountpoint":"C:","usedPercent":12}]`, 2, 12},
		{"optical drive from an older agent", `[{"name":"/dev/sr0","size":"1.00GB (1.00GB used, 0.00GB free, 100.0% used)","mountpoint":"/mnt"}]`, 1, -1},
		{"unknown size text", `[{"name":"/dev/sda1","size":"50G","mountpoint":"/"}]`, 1, -1},
		{"not a list", `{"a":1}`, 0, -1},
		{"empty", ``, 0, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			disks := ParseDiskDetails([]byte(tc.raw))
			if len(disks) != tc.disks {
				t.Fatalf("got %d disks, want %d", len(disks), tc.disks)
			}
			got := MaxDiskUsage(disks)
			if tc.fullest < 0 {
				if got != nil {
					t.Fatalf("fullest = %v, want unknown", *got)
				}
				return
			}
			if got == nil || *got != tc.fullest {
				t.Fatalf("fullest = %v, want %v", got, tc.fullest)
			}
		})
	}
}

func TestParseDiskDetails_OlderAgentBytes(t *testing.T) {
	t.Parallel()
	d := ParseDiskDetails([]byte(`[{"name":"/dev/sda1","size":"50.00GB (45.00GB used, 5.00GB free, 90.0% used)","mountpoint":"/"}]`))[0]
	if d.TotalBytes != 50<<30 || d.UsedBytes != 45<<30 || d.FreeBytes != 5<<30 {
		t.Fatalf("got %d/%d/%d", d.TotalBytes, d.UsedBytes, d.FreeBytes)
	}
}
