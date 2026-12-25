package services

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"patchmon-agent/pkg/models"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

type windowsServices struct{}

// Detect returns the service manager of this host.
func Detect() (Manager, error) { return windowsServices{}, nil }

func withServiceManager(do func(windows.Handle) error) error {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return fmt.Errorf("open the service manager: %w", err)
	}
	defer func() { _ = windows.CloseServiceHandle(h) }()
	return do(h)
}

func activeServices(scm windows.Handle) ([]windows.ENUM_SERVICE_STATUS_PROCESS, error) {
	var needed, count uint32
	var buf []byte
	for range 10 {
		var p *byte
		if len(buf) > 0 {
			p = &buf[0]
		}
		err := windows.EnumServicesStatusEx(scm, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_ACTIVE,
			p, uint32(len(buf)), &needed, &count, nil, nil)
		if err == nil {
			if count == 0 {
				return nil, nil
			}
			return unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(p)), count), nil
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return nil, fmt.Errorf("list services: %w", err)
		}
		buf = make([]byte, len(buf)+int(needed))
	}
	return nil, errors.New("list services: the list kept growing")
}

// openService asks only for the rights to look at the service, which protected services grant too.
func openService(scm windows.Handle, name string) (*mgr.Service, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenService(scm, p, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Name: name, Handle: h}, nil
}

func (windowsServices) Running(ctx context.Context) (services []Service, err error) {
	err = withServiceManager(func(scm windows.Handle) error {
		active, err := activeServices(scm)
		if err != nil {
			return err
		}
		for _, a := range active {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if a.ServiceStatusProcess.CurrentState != windows.SERVICE_RUNNING {
				continue
			}
			name := windows.UTF16PtrToString(a.ServiceName)
			s, err := openService(scm, name)
			if err != nil {
				continue
			}
			cfg, err := s.Config()
			_ = s.Close()
			if err == nil && winKeepsRunning(name, a.ServiceStatusProcess.ServiceType, cfg.StartType) {
				services = append(services, Service{Name: name, DisplayName: cfg.DisplayName, KeepsRunning: true, StartsAtBoot: true})
			}
		}
		return nil
	})
	return services, err
}

func (windowsServices) States(ctx context.Context, names []string) (map[string]State, error) {
	states := make(map[string]State, len(names))
	err := withServiceManager(func(scm windows.Handle) error {
		for _, name := range names {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s, err := openService(scm, name)
			if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				states[name] = models.ServiceRemoved
				continue
			}
			if err != nil {
				return fmt.Errorf("open service %s: %w", name, err)
			}
			status, err := s.Query()
			var cfg mgr.Config
			if err == nil {
				cfg, err = s.Config()
			}
			_ = s.Close()
			if err != nil {
				return fmt.Errorf("query service %s: %w", name, err)
			}
			states[name] = winState(uint32(status.State), status.Win32ExitCode, cfg.StartType)
		}
		return nil
	})
	return states, err
}
