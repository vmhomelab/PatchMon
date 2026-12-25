package commands

import (
	"context"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"patchmon-agent/internal/client"
	"patchmon-agent/internal/services"
	"patchmon-agent/internal/system"
	"patchmon-agent/pkg/models"
)

const serviceStateFile = "services.json"

// serviceWatcher returns the watcher of this host, or nil without a known service manager.
// Replaced in tests.
var serviceWatcher = sync.OnceValue(func() *services.Watcher {
	manager, err := services.Detect()
	if err != nil {
		logger.WithError(err).Info("Services are not checked after patching and restarts")
		return nil
	}
	return services.NewWatcher(manager,
		filepath.Join(filepath.Dir(cfgManager.GetConfigFile()), serviceStateFile),
		services.DefaultTiming(runtime.GOOS == "windows"),
		func() time.Time {
			if boot := system.New(logger).GetSystemInfo().BootTime; boot != nil {
				return *boot
			}
			return time.Time{}
		},
		func(ctx context.Context, report models.ServiceReport) error {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return client.New(cfgManager, logger).SendServiceReport(ctx, report)
		},
		logger)
})

func startServiceWatcher(ctx context.Context) {
	if w := serviceWatcher(); w != nil {
		go w.Run(ctx)
	}
}

// rememberServices notes the running services for the comparison after the next restart.
func rememberServices(ctx context.Context) {
	if w := serviceWatcher(); w != nil {
		w.Remember(ctx)
	}
}

func beginServiceCheck(ctx context.Context, patchRunID string, dryRun bool) *services.PatchCheck {
	if dryRun {
		return nil
	}
	w := serviceWatcher()
	if w == nil {
		return nil
	}
	return w.BeginPatch(ctx, patchRunID)
}
