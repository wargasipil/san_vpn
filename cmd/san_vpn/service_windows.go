//go:build windows

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
)

func platformServices() *serviceEnv {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return &serviceEnv{
		m:         scmManager{},
		root:      state.NodeDir(),
		binDir:    filepath.Join(pf, "san_vpn"),
		binName:   "san_vpn.exe",
		name:      func(profile string) string { return "san_vpn-" + profile },
		secure:    func(dir string) error { return state.EnsureDir(dir, true) },
		elevated:  osnet.Elevated,
		exe:       os.Executable,
		versionOf: binaryVersion,
		relaunch:  offerElevation,
	}
}

// scmManager is the Windows Service Control Manager.
type scmManager struct{}

func (scmManager) Supported() error { return nil }

// State asks with the least access, so it works unelevated too: `status`
// and the check in `up` use it.
func (scmManager) State(name string) (svcState, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "", fmt.Errorf("open the service manager: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return svcNotInstalled, nil
	}
	if err != nil {
		return "", fmt.Errorf("open service %s: %w", name, err)
	}
	defer windows.CloseServiceHandle(h)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return "", err
	}
	switch st.CurrentState {
	case windows.SERVICE_RUNNING:
		return svcRunning, nil
	case windows.SERVICE_START_PENDING, windows.SERVICE_CONTINUE_PENDING:
		return svcStarting, nil
	case windows.SERVICE_STOP_PENDING, windows.SERVICE_PAUSE_PENDING:
		return svcStopping, nil
	default:
		if st.Win32ExitCode != 0 && st.Win32ExitCode != uint32(windows.ERROR_SERVICE_NEVER_STARTED) {
			return svcFailed, nil
		}
		return svcStopped, nil
	}
}

func (scmManager) Install(spec svcSpec) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("open the service manager: %w", err)
	}
	defer m.Disconnect()
	ws := windowsSettings(spec)
	cfg := mgr.Config{
		StartType:        mgr.StartManual,
		ErrorControl:     mgr.ErrorNormal,
		DisplayName:      ws.DisplayName,
		Description:      ws.Description,
		Dependencies:     ws.Dependencies,
		DelayedAutoStart: ws.DelayedAutoStart,
		SidType:          windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}
	if ws.AutoStart {
		cfg.StartType = mgr.StartAutomatic
	}
	s, err := m.OpenService(spec.Name)
	if err != nil {
		if s, err = m.CreateService(spec.Name, spec.Exe, cfg, spec.Args...); err != nil {
			return fmt.Errorf("create service %s: %w", spec.Name, err)
		}
	} else {
		have, err := s.Config()
		if err != nil {
			s.Close()
			return err
		}
		cfg.ServiceType = have.ServiceType
		cfg.BinaryPathName = ws.BinaryPath
		cfg.ServiceStartName = have.ServiceStartName
		if err := s.UpdateConfig(cfg); err != nil {
			s.Close()
			return fmt.Errorf("update service %s: %w", spec.Name, err)
		}
	}
	defer s.Close()
	var actions []mgr.RecoveryAction
	for _, d := range ws.Recovery {
		actions = append(actions, mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: d})
	}
	if err := s.SetRecoveryActions(actions, uint32(ws.ResetPeriod/time.Second)); err != nil {
		return fmt.Errorf("set recovery of %s: %w", spec.Name, err)
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(ws.RecoverOnNonCrash); err != nil {
		return fmt.Errorf("set recovery of %s: %w", spec.Name, err)
	}
	// Its source in the Application event log, for start, stop and errors.
	_ = eventlog.Remove(spec.Name)
	if err := eventlog.InstallAsEventCreate(spec.Name, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil {
		return fmt.Errorf("register event log source %s: %w", spec.Name, err)
	}
	return nil
}

func (scmManager) Uninstall(name string, _ bool) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("open the service manager: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("open service %s: %w", name, err)
	}
	err = s.Delete()
	s.Close()
	if err != nil {
		return fmt.Errorf("delete service %s: %w", name, err)
	}
	_ = eventlog.Remove(name)
	// Deleting takes effect once every handle is closed; wait for it, so an
	// install straight after does not meet "marked for deletion".
	for i := 0; i < 50; i++ {
		if st, err := (scmManager{}).State(name); err == nil && st == svcNotInstalled {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (scmManager) open(name string) (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, fmt.Errorf("open the service manager: %w", err)
	}
	s, err := m.OpenService(name)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("open service %s: %w", name, err)
	}
	return m, s, nil
}

// waitFor polls the service until it leaves the pending state from, or the
// time is up.
func waitFor(s *mgr.Service, from svc.State, limit time.Duration) (svc.Status, error) {
	deadline := time.Now().Add(limit)
	for {
		st, err := s.Query()
		if err != nil || st.State != from || time.Now().After(deadline) {
			return st, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (w scmManager) Start(name string) error {
	m, s, err := w.open(name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("start %s: %w", name, err)
	}
	st, err := waitFor(s, svc.StartPending, 30*time.Second)
	if err != nil {
		return err
	}
	if st.State == svc.Stopped {
		return fmt.Errorf("%s stopped right after it started; see: san_vpn service logs", name)
	}
	return nil
}

func (w scmManager) Stop(name string) error {
	m, s, err := w.open(name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Control(svc.Stop)
	if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stop %s: %w", name, err)
	}
	if st.State != svc.Stopped {
		if st, err = waitFor(s, svc.StopPending, 40*time.Second); err != nil {
			return err
		}
		if st.State == svc.Running {
			st, err = waitFor(s, svc.Running, 5*time.Second)
		}
		if err == nil && st.State != svc.Stopped {
			return fmt.Errorf("%s did not stop within 40s", name)
		}
	}
	return err
}

func (scmManager) Logs(ctx context.Context, _ svcSpec, logDir string, lines int, follow bool, w io.Writer) error {
	err := tailLog(ctx, logDir, lines, follow, w, 500*time.Millisecond)
	if errors.Is(err, os.ErrPermission) {
		return errors.New("san_vpn service logs needs an administrator terminal: the log is in the service's folder, which only administrators may read")
	}
	return err
}

// runAsService runs profile's service: under the Service Control Manager
// when it started us, else in the foreground, as `up` does.
func runAsService(ctx context.Context, e *serviceEnv, profile string) error {
	is, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !is {
		return serveProfile(ctx, e, profile, slog.Default())
	}
	logs, err := openLog(filepath.Join(e.dir(profile), "logs"), logMax)
	if err != nil {
		return err
	}
	defer logs.Close()
	elog, err := eventlog.Open(e.name(profile))
	if err != nil {
		elog = nil // the log file still has everything
	}
	h := &winService{e: e, profile: profile, elog: elog,
		log: slog.New(eventHandler{slog.NewTextHandler(logs, &slog.HandlerOptions{Level: serviceLevel(e, profile)}), elog})}
	defer func() {
		if elog != nil {
			_ = elog.Close()
		}
	}()
	return svc.Run(e.name(profile), h)
}

type winService struct {
	e       *serviceEnv
	profile string
	elog    *eventlog.Log
	log     *slog.Logger
}

func (h *winService) event(id uint32, err bool, msg string) {
	if h.elog == nil {
		return
	}
	if err {
		_ = h.elog.Error(id, msg)
	} else {
		_ = h.elog.Info(id, msg)
	}
}

// Execute is the service's life: bring the membership up, and on Stop or
// shutdown take it down cleanly. Failing on its own, it stops with an error
// code, so Windows' recovery starts it again.
func (h *winService) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serveProfile(ctx, h.e, h.profile, h.log) }()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	h.log.Info("service started", "service", h.e.name(h.profile))
	h.event(1, false, "San VPN started (profile "+h.profile+")")
	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending, WaitHint: 30000}
				cancel()
				select {
				case <-done:
				case <-time.After(30 * time.Second):
					h.log.Warn("the tunnel did not go down within 30s")
				}
				h.log.Info("service stopped")
				h.event(2, false, "San VPN stopped (profile "+h.profile+")")
				return false, 0
			}
		case err := <-done:
			if err == nil {
				err = errors.New("ended on its own")
			}
			h.log.Error("service failed", "err", err)
			h.event(3, true, "San VPN failed (profile "+h.profile+"): "+err.Error())
			return true, 1
		}
	}
}

// eventHandler sends error records to the Windows event log as well.
type eventHandler struct {
	slog.Handler
	elog *eventlog.Log
}

func (h eventHandler) Handle(ctx context.Context, r slog.Record) error {
	if h.elog != nil && r.Level >= slog.LevelError {
		msg := r.Message
		r.Attrs(func(a slog.Attr) bool { msg += " " + a.String(); return true })
		_ = h.elog.Error(3, msg)
	}
	return h.Handler.Handle(ctx, r)
}

func (h eventHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return eventHandler{h.Handler.WithAttrs(as), h.elog}
}

func (h eventHandler) WithGroup(name string) slog.Handler {
	return eventHandler{h.Handler.WithGroup(name), h.elog}
}

// offerElevation asks, in an interactive console, whether to run the
// command again in an administrator window, and opens one (a UAC prompt) if
// so. The window stays open to show the result.
func offerElevation(what string, args []string, w io.Writer) bool {
	var mode uint32
	if windows.GetConsoleMode(windows.Handle(os.Stdin.Fd()), &mode) != nil {
		return false // not typed at a console: a script gets the plain error
	}
	fmt.Fprintf(w, "%s needs an administrator. Open an administrator window and run it there? [y/N] ", what)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	quoted := []string{syscall.EscapeArg(exe)}
	for _, a := range args {
		quoted = append(quoted, syscall.EscapeArg(a))
	}
	params := `/s /k "` + strings.Join(quoted, " ") + `"`
	cwd, _ := os.Getwd()
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString("cmd.exe")
	p, _ := windows.UTF16PtrFromString(params)
	dir, _ := windows.UTF16PtrFromString(cwd)
	if err := windows.ShellExecute(0, verb, file, p, dir, windows.SW_NORMAL); err != nil {
		fmt.Fprintf(w, "could not open an administrator window: %v\n", err)
		return false
	}
	fmt.Fprintln(w, "opened an administrator window; the command carries on there")
	return true
}
