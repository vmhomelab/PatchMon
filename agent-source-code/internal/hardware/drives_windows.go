package hardware

import (
	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/windows"
)

// fixedDrives lists the lettered local drives. It asks Windows directly, since gopsutil
// also probes floppy, DVD and network drives and returns nothing at all if that listing
// fails or runs into the deadline.
func fixedDrives() ([]disk.PartitionStat, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	var drives []disk.PartitionStat
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		name := string(rune('A'+i)) + ":"
		root, err := windows.UTF16PtrFromString(name + `\`)
		if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
			continue
		}
		drive := disk.PartitionStat{Device: name, Mountpoint: name, Opts: []string{"rw"}}
		fsName := make([]uint16, windows.MAX_PATH+1)
		var flags uint32
		if windows.GetVolumeInformation(root, nil, 0, nil, nil, &flags, &fsName[0], uint32(len(fsName))) == nil {
			drive.Fstype = windows.UTF16ToString(fsName)
			if flags&windows.FILE_READ_ONLY_VOLUME != 0 {
				drive.Opts = []string{"ro"}
			}
		}
		drives = append(drives, drive)
	}
	return drives, nil
}

// usagePath turns "C:", which means the current directory on C, into the root of the drive.
func usagePath(mountpoint string) string {
	if len(mountpoint) == 2 && mountpoint[1] == ':' {
		return mountpoint + `\`
	}
	return mountpoint
}
