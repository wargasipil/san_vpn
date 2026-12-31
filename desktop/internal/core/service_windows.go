//go:build windows

package core

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// ServiceName is the Windows service `san_vpn service install` makes for
// profile, as cmd/san_vpn/service_windows.go names it.
func ServiceName(profile string) string { return "san_vpn-" + profile }

// serviceActive says whether the Windows service name holds, or is about to
// hold, a tunnel: running, starting or stopping. It only reads, with the
// least access (connect to the service manager, query the service's
// status), as `san_vpn status` does; a service that does not exist is not
// active.
func serviceActive(name string) (bool, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, fmt.Errorf("open the service manager: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	h, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open service %s: %w", name, err)
	}
	s := &mgr.Service{Name: name, Handle: h}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return false, fmt.Errorf("query service %s: %w", name, err)
	}
	switch st.State {
	case svc.Running, svc.StartPending, svc.ContinuePending, svc.StopPending, svc.PausePending:
		return true, nil
	}
	return false, nil
}
