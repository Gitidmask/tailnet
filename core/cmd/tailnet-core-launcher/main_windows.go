//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const coreExecutableName = "tailnet-core.exe"

func resolveCorePath(launcherPath string) (string, error) {
	trimmed := filepath.Clean(launcherPath)
	if trimmed == "" || trimmed == "." {
		return "", errors.New("launcher executable path is unknown")
	}
	corePath := filepath.Join(filepath.Dir(trimmed), coreExecutableName)
	info, err := os.Stat(corePath)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", coreExecutableName, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", corePath)
	}
	return corePath, nil
}

func createKillOnCloseJob(pid int) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	closeJob := true
	defer func() {
		if closeJob {
			_ = windows.CloseHandle(job)
		}
	}()

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		return 0, fmt.Errorf("configure job object: %w", err)
	}

	process, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(pid),
	)
	if err != nil {
		return 0, fmt.Errorf("open child process %d: %w", pid, err)
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return 0, fmt.Errorf("assign child process %d to job: %w", pid, err)
	}

	closeJob = false
	return job, nil
}

func launch(corePath string, args []string) error {
	cmd := exec.Command(corePath, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", corePath, err)
	}

	job, err := createKillOnCloseJob(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return err
	}
	defer windows.CloseHandle(job)

	waitErr := cmd.Wait()
	if waitErr == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitError{code: exitErr.ExitCode()}
	}
	return fmt.Errorf("wait for %s: %w", corePath, waitErr)
}

type exitError struct {
	code int
}

func (e exitError) Error() string {
	return fmt.Sprintf("tailnet-core exited with code %d", e.code)
}

func run() int {
	launcherPath, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "tailnet-core-launcher: resolve executable: %v\n", err)
		return 1
	}
	corePath, err := resolveCorePath(launcherPath)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "tailnet-core-launcher: %v\n", err)
		return 1
	}
	if err := launch(corePath, os.Args[1:]); err != nil {
		var exitState exitError
		if errors.As(err, &exitState) {
			return exitState.code
		}
		_, _ = fmt.Fprintf(os.Stderr, "tailnet-core-launcher: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run())
}
