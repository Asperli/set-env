package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestProcessActionNoneAndMissingProcess(t *testing.T) {
	if err := applyProcessAction(appConfig{}, "Igel1"); err != nil {
		t.Fatal(err)
	}
	cfg := appConfig{Process: processAction{Kind: processKill, Executables: []string{"set-env-missing-probe.exe"}}}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
}

func TestKillProbeProcess(t *testing.T) {
	probe, cleanup := startProbe(t, "/c", "ping", "-n", "30", "127.0.0.1")
	defer cleanup()

	cfg := appConfig{Process: processAction{Kind: processKill, Executables: []string{filepath.Base(probe)}}}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
	if running, err := processIDsByName(filepath.Base(probe)); err != nil {
		t.Fatal(err)
	} else if len(running) != 0 {
		t.Fatalf("still running: %v", running)
	}
}

func TestRestartPassesVariableWhenNotRunning(t *testing.T) {
	dir := t.TempDir()
	probe := copyProbeExecutable(t, dir)
	out := filepath.Join(dir, "wert.txt")
	command := fmt.Sprintf("%s /c echo %%SET_ENV_PROBE_VAR%% > %s", quoteCommand(probe), quoteCommand(out))
	cfg := appConfig{
		Variable: "SET_ENV_PROBE_VAR",
		Process: processAction{
			Kind:           processRestart,
			Executables:    []string{filepath.Base(probe)},
			CommandLine:    command,
			StartIfMissing: true,
		},
	}
	if err := applyProcessAction(cfg, "Igel9"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var text string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(out)
		if err == nil {
			text = strings.TrimSpace(string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})))
			if text != "" {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if text != "Igel9" {
		t.Fatalf("written value = %q", text)
	}
}

func TestRestartUsesConfiguredWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "arbeit")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	probe := copyProbeExecutable(t, dir)
	out := filepath.Join(dir, "cwd.txt")
	cfg := appConfig{
		Variable: "SET_ENV_PROBE_VAR",
		Process: processAction{
			Kind:             processRestart,
			Executables:      []string{filepath.Base(probe)},
			CommandLine:      fmt.Sprintf("%s /c cd > %s", quoteCommand(probe), quoteCommand(out)),
			WorkingDirectory: work,
			StartIfMissing:   true,
		},
	}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var text string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(out)
		if err == nil {
			text = strings.TrimSpace(string(data))
			if text != "" {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.EqualFold(text, work) {
		t.Fatalf("workdir = %q, want %q", text, work)
	}
}

func TestInhibitRunningSkipsStart(t *testing.T) {
	probe, cleanup := startProbe(t, "/c", "ping", "-n", "30", "127.0.0.1")
	defer cleanup()
	marker := filepath.Join(filepath.Dir(probe), "gestartet.txt")
	cfg := appConfig{
		Variable: "SET_ENV_PROBE_VAR",
		Process: processAction{
			Kind:           processKill,
			Executables:    []string{"set-env-missing-probe.exe"},
			CommandLine:    fmt.Sprintf("%s /c echo ja> %s", quoteCommand(probe), quoteCommand(marker)),
			Inhibit:        filepath.Base(probe),
			StartIfMissing: true,
		},
	}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("command started although the inhibit program was running")
	}
}

func TestRestartWithStartenRespectsInhibit(t *testing.T) {
	probe, cleanup := startProbe(t, "/c", "ping", "-n", "30", "127.0.0.1")
	defer cleanup()
	marker := filepath.Join(filepath.Dir(probe), "gestartet.txt")
	cfg := appConfig{
		Variable: "SET_ENV_PROBE_VAR",
		Process: processAction{
			Kind:           processRestart,
			Executables:    []string{"set-env-missing-probe.exe"},
			CommandLine:    fmt.Sprintf("%s /c echo ja> %s", quoteCommand(probe), quoteCommand(marker)),
			Inhibit:        filepath.Base(probe),
			StartIfMissing: true,
		},
	}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("restart started although starten was on and the inhibit program was running")
	}
}

func TestRestartStartsEvenWhenNothingWasRunning(t *testing.T) {
	dir := t.TempDir()
	probe := copyProbeExecutable(t, dir)
	marker := filepath.Join(dir, "gestartet.txt")
	cfg := appConfig{
		Variable: "SET_ENV_PROBE_VAR",
		Process: processAction{
			Kind:        processRestart,
			Executables: []string{filepath.Base(probe)},
			CommandLine: fmt.Sprintf("%s /c echo nein> %s", quoteCommand(probe), quoteCommand(marker)),
		},
	}
	if err := applyProcessAction(cfg, "Igel1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("restart did not start the command")
}

func TestEnvironmentBlockOmitsClearedVariable(t *testing.T) {
	t.Setenv("SET_ENV_CLEAR_PROBE", "alt")
	cleared, err := environmentBlock("SET_ENV_CLEAR_PROBE", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(envBlockText(cleared), "SET_ENV_CLEAR_PROBE=") {
		t.Fatal("cleared variable is still present")
	}
	restored, err := environmentBlock("SET_ENV_CLEAR_PROBE", "Igel1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(envBlockText(restored), "SET_ENV_CLEAR_PROBE=Igel1") {
		t.Fatal("new value missing")
	}
}

func envBlockText(block []uint16) string {
	var b strings.Builder
	for _, value := range block {
		if value == 0 {
			b.WriteByte('\n')
			continue
		}
		b.WriteRune(rune(value))
	}
	return b.String()
}

func TestForeignProcessIsNotKilled(t *testing.T) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		t.Fatal(err)
	}
	sid, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	self := uint32(os.Getpid())
	var foreignName string
	var foreignPID uint32
	for {
		exe := windows.UTF16ToString(entry.ExeFile[:])
		if entry.ProcessID != 0 && entry.ProcessID != self && exe != "" {
			owned, err := ownedByUser(entry.ProcessID, sid)
			if err != nil {
				t.Fatal(err)
			}
			if !owned {
				foreignName = exe
				foreignPID = entry.ProcessID
				break
			}
		}
		err = windows.Process32Next(snapshot, &entry)
		if err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			t.Fatal(err)
		}
	}
	if foreignPID == 0 {
		t.Fatal("no process of another account was visible")
	}
	ids, err := processIDsByName(foreignName)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if id == foreignPID {
			t.Fatalf("process %s pid %d belongs to another account", foreignName, foreignPID)
		}
	}
}

func TestFirstCommandToken(t *testing.T) {
	if got := firstCommandToken(`"C:\Program Files\App\App.exe" /reset`); got != `C:\Program Files\App\App.exe` {
		t.Fatalf("quoted = %q", got)
	}
	if got := firstCommandToken(`C:\App\App.exe /reset`); got != `C:\App\App.exe` {
		t.Fatalf("plain = %q", got)
	}
}

func startProbe(t *testing.T, args ...string) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	probe := copyProbeExecutable(t, dir)
	cmd := exec.Command(probe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ids, err := processIDsByName(filepath.Base(probe))
		if err != nil {
			_ = cmd.Process.Kill()
			t.Fatal(err)
		}
		if len(ids) > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	return probe, func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
}

func copyProbeExecutable(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "set-env-probe.exe")
	if err := os.WriteFile(dst, data, 0o700); err != nil {
		t.Fatal(err)
	}
	return dst
}

func quoteCommand(path string) string {
	return `"` + strings.ReplaceAll(path, `"`, "") + `"`
}
