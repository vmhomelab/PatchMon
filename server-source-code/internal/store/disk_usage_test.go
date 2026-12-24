package store

import (
	"context"
	"testing"
)

func TestDiskUsage_StoredFromPingAndSortable(t *testing.T) {
	d, hosts := identityTestDB(t)
	ctx := context.Background()
	full, empty, unknown := pendingHost(t, hosts), pendingHost(t, hosts), pendingHost(t, hosts)

	ping := func(id, disks string) {
		t.Helper()
		if err := hosts.UpdateMetrics(ctx, id, HostMetricsParams{DiskDetails: []byte(disks)}); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(id string) *float64 {
		t.Helper()
		var p *float64
		if err := d.RawQueryRow(ctx, `SELECT disk_used_percent FROM hosts WHERE id = $1`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	ping(full.ID, `[{"name":"/dev/sda1","mountpoint":"/","size":"10.00GB (9.50GB used, 0.50GB free, 95.0% used)"}]`)
	ping(empty.ID, `[{"name":"/dev/sda1","mountpoint":"/","usedPercent":12.5}]`)

	// A ping without disk data keeps the last known value.
	if err := hosts.UpdateMetrics(ctx, full.ID, HostMetricsParams{}); err != nil {
		t.Fatal(err)
	}
	if p := stored(full.ID); p == nil || *p != 95 {
		t.Fatalf("after a ping without disks: %v, want 95", p)
	}

	res, err := NewDashboardStore(d).GetHostsWithCounts(ctx, HostsListParams{
		Sort: "disk_usage", Order: "desc", Filter: "selected", SelectedIDs: []string{unknown.ID, empty.ID, full.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{full.ID, empty.ID, unknown.ID}
	if len(res.Items) != len(want) {
		t.Fatalf("got %d hosts, want %d", len(res.Items), len(want))
	}
	for i, id := range want {
		if res.Items[i]["id"] != id {
			t.Errorf("position %d: got %v, want %s", i, res.Items[i]["id"], id)
		}
	}

	// Disk data without a usable volume clears the value instead of keeping a stale one.
	ping(full.ID, `[{"name":"D:","mountpoint":"D:","usedPercent":100,"readOnly":true}]`)
	if p := stored(full.ID); p != nil {
		t.Fatalf("read-only volumes only: %v, want NULL", *p)
	}
}
