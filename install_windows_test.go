package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These run install.ps1 in Windows PowerShell, with a stand-in for
// Invoke-WebRequest that copies from a local folder. PATH is left alone here;
// the Install workflow covers it on a throwaway machine.

func windowsInstall(t *testing.T, machine, downloads, dir string) (string, error) {
	t.Helper()
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", `
function Invoke-WebRequest { param([switch]$UseBasicParsing, $Uri, $OutFile)
	if ($Uri -notlike 'https://github.com/ewilazarus/rig/releases/latest/download/*') { throw "unexpected $Uri" }
	Copy-Item -ErrorAction Stop (Join-Path $env:FAKE_DOWNLOADS ($Uri -split '/')[-1]) $OutFile }
$env:PROCESSOR_ARCHITEW6432 = ''
$env:PROCESSOR_ARCHITECTURE = $env:FAKE_MACHINE
Get-Content -Raw install.ps1 | Invoke-Expression`)
	cmd.Env = append(os.Environ(), "FAKE_DOWNLOADS="+downloads, "FAKE_MACHINE="+machine,
		"RIG_INSTALL_DIR="+dir, "RIG_NO_MODIFY_PATH=1",
		// Under PowerShell 7 this names its modules, which 5.1 can't load.
		"PSModulePath=")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func publishZip(t *testing.T, downloads, archive string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(exe) // the test binary acts as rig; see TestMain
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("rig.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	writeAll(t, filepath.Join(downloads, archive), buf.Bytes())
	writeAll(t, filepath.Join(downloads, "checksums.txt"),
		fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(buf.Bytes()), archive))
}

func writeAll(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsInstallAndUpdate(t *testing.T) {
	for machine, archive := range map[string]string{
		"AMD64": "rig_windows_amd64.zip",
		"ARM64": "rig_windows_arm64.zip",
	} {
		t.Run(machine, func(t *testing.T) {
			t.Parallel()
			downloads, dir := t.TempDir(), filepath.Join(t.TempDir(), "my tools")
			publishZip(t, downloads, archive)
			for range 2 { // the second run replaces the first
				out, err := windowsInstall(t, machine, downloads, dir)
				if err != nil || !strings.Contains(out, "installed rig ") {
					t.Fatalf("%v\n%s", err, out)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "rig.exe")); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestWindowsInstallRefuses(t *testing.T) {
	const archive = "rig_windows_amd64.zip"
	for _, c := range []struct {
		name, machine, want string
		prepare             func(t *testing.T, downloads string)
	}{
		{"wrong checksum", "AMD64", "checksum", func(t *testing.T, downloads string) {
			publishZip(t, downloads, archive)
			writeAll(t, filepath.Join(downloads, archive), []byte("tampered"))
		}},
		{"missing checksum", "AMD64", "checksum", func(t *testing.T, downloads string) {
			publishZip(t, downloads, archive)
			writeAll(t, filepath.Join(downloads, "checksums.txt"), nil)
		}},
		{"failed download", "AMD64", "could not download", func(*testing.T, string) {}},
		{"unknown processor", "x86", "x86 processors", func(*testing.T, string) {}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			downloads, dir := t.TempDir(), t.TempDir()
			c.prepare(t, downloads)
			out, err := windowsInstall(t, c.machine, downloads, dir)
			if err == nil || !strings.Contains(out, c.want) {
				t.Errorf("err %v, output: %s", err, out)
			}
			if _, err := os.Stat(filepath.Join(dir, "rig.exe")); err == nil {
				t.Error("installed anyway")
			}
		})
	}
}

func TestWindowsInstallKeepsAnotherProgramCalledRig(t *testing.T) {
	t.Parallel()
	downloads, dir := t.TempDir(), t.TempDir()
	publishZip(t, downloads, "rig_windows_amd64.zip")
	path := filepath.Join(dir, "rig.exe")
	writeAll(t, path, []byte("something else"))
	out, err := windowsInstall(t, "AMD64", downloads, dir)
	if err == nil || !strings.Contains(out, "RIG_INSTALL_DIR") {
		t.Errorf("err %v, output: %s", err, out)
	}
	if got, _ := os.ReadFile(path); string(got) != "something else" {
		t.Error("replaced another program")
	}
}
