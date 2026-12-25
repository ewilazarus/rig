package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const installed = "#!/bin/sh\necho 'rig v9.9.9'\n"

// installer runs install.sh with stand-ins for uname and curl, so that it
// sees the system we choose and downloads from a local folder.
type installer struct {
	t                    *testing.T
	home, downloads, bin string
	system, machine      string
	path                 string
}

func newInstaller(t *testing.T, system, machine string) *installer {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for Linux and macOS")
	}
	t.Parallel()
	root := t.TempDir()
	in := &installer{
		t: t, system: system, machine: machine,
		home:      filepath.Join(root, "home"),
		downloads: filepath.Join(root, "downloads"),
		bin:       filepath.Join(root, "bin"),
	}
	for _, dir := range []string{in.home, in.downloads, in.bin} {
		mustMkdir(t, dir)
	}
	in.path = in.bin + ":" + os.Getenv("PATH")
	in.write(filepath.Join(in.bin, "uname"), `#!/bin/sh
case "$1" in -s) echo "$FAKE_SYSTEM" ;; -m) echo "$FAKE_MACHINE" ;; esac
`)
	in.write(filepath.Join(in.bin, "curl"), `#!/bin/sh
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out="$2"; shift ;;
	https://github.com/ewilazarus/rig/releases/latest/download/*) url="$1" ;;
	esac
	shift
done
cp "$FAKE_DOWNLOADS/${url##*/}" "$out" 2>/dev/null || { echo "curl: (22) 404" >&2; exit 22; }
`)
	return in
}

func (in *installer) write(path, content string) {
	in.t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		in.t.Fatal(err)
	}
}

// publish puts an archive and its checksum where the fake curl finds them.
func (in *installer) publish(archive string) {
	in.t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "rig", Mode: 0o755, Size: int64(len(installed))}); err != nil {
		in.t.Fatal(err)
	}
	tw.Write([]byte(installed))
	tw.Close()
	gz.Close()
	in.write(filepath.Join(in.downloads, archive), buf.String())
	in.write(filepath.Join(in.downloads, "checksums.txt"),
		fmt.Sprintf("%x  %s\n", sha256.Sum256(buf.Bytes()), archive))
}

func (in *installer) run(env ...string) (string, error) {
	in.t.Helper()
	script, err := os.Open("install.sh")
	if err != nil {
		in.t.Fatal(err)
	}
	defer script.Close()
	cmd := exec.Command("sh")
	cmd.Stdin = script // as in `curl ... | sh`
	cmd.Env = append([]string{
		"HOME=" + in.home, "PATH=" + in.path, "FAKE_DOWNLOADS=" + in.downloads,
		"FAKE_SYSTEM=" + in.system, "FAKE_MACHINE=" + in.machine,
	}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallPicksTheArchiveForTheSystem(t *testing.T) {
	for _, c := range []struct{ system, machine, archive string }{
		{"Linux", "x86_64", "rig_linux_amd64.tar.gz"},
		{"Linux", "aarch64", "rig_linux_arm64.tar.gz"},
		{"Darwin", "x86_64", "rig_macos_amd64.tar.gz"},
		{"Darwin", "arm64", "rig_macos_arm64.tar.gz"},
	} {
		t.Run(c.archive, func(t *testing.T) {
			in := newInstaller(t, c.system, c.machine)
			in.publish(c.archive)
			out, err := in.run()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got, err := os.ReadFile(filepath.Join(in.home, ".local/bin/rig"))
			if err != nil || string(got) != installed {
				t.Fatalf("installed %q, %v", got, err)
			}
			if !strings.Contains(out, "rig v9.9.9") || !strings.Contains(out, "not on your PATH") {
				t.Errorf("output: %s", out)
			}
		})
	}
}

func TestInstallToChosenFolderReplacesOldVersion(t *testing.T) {
	in := newInstaller(t, "Linux", "x86_64")
	in.publish("rig_linux_amd64.tar.gz")
	dir := filepath.Join(in.home, "my tools")
	mustMkdir(t, dir)
	in.write(filepath.Join(dir, "rig"), "#!/bin/sh\necho 'rig v0.1.0'\n")
	in.path += ":" + dir
	out, err := in.run("RIG_INSTALL_DIR=" + dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "rig")); string(got) != installed {
		t.Errorf("not replaced: %q", got)
	}
	if strings.Contains(out, "not on your PATH") {
		t.Errorf("wrong PATH note: %s", out)
	}
}

func TestInstallRefuses(t *testing.T) {
	const linux = "rig_linux_amd64.tar.gz"
	for _, c := range []struct {
		name, system, machine, want string
		prepare                     func(*installer)
	}{
		{"wrong checksum", "Linux", "x86_64", "checksum", func(in *installer) {
			in.publish(linux)
			in.write(filepath.Join(in.downloads, linux), "tampered")
		}},
		{"missing checksum", "Linux", "x86_64", "checksum", func(in *installer) {
			in.publish(linux)
			in.write(filepath.Join(in.downloads, "checksums.txt"), "")
		}},
		{"failed download", "Linux", "x86_64", "download", func(*installer) {}},
		{"Windows", "MINGW64_NT-10.0", "x86_64", "releases/latest", func(*installer) {}},
		{"unknown processor", "Linux", "riscv64", "riscv64", func(*installer) {}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := newInstaller(t, c.system, c.machine)
			c.prepare(in)
			out, err := in.run()
			if err == nil || !strings.Contains(out, c.want) {
				t.Errorf("err %v, output: %s", err, out)
			}
			if _, err := os.Stat(filepath.Join(in.home, ".local/bin/rig")); err == nil {
				t.Error("installed anyway")
			}
		})
	}
}

func TestInstallKeepsAnotherProgramCalledRig(t *testing.T) {
	in := newInstaller(t, "Darwin", "arm64")
	in.publish("rig_macos_arm64.tar.gz")
	other := "#!/bin/sh\necho 'RIG -- The R Installation Manager 0.7.0'\n"
	mustMkdir(t, filepath.Join(in.home, ".local/bin"))
	path := filepath.Join(in.home, ".local/bin/rig")
	in.write(path, other)
	out, err := in.run()
	if err == nil || !strings.Contains(out, "RIG_INSTALL_DIR") {
		t.Errorf("err %v, output: %s", err, out)
	}
	if got, _ := os.ReadFile(path); string(got) != other {
		t.Error("replaced another program")
	}
}

// A download cut short must not run half of the script.
func TestInstallCutShortDoesNothing(t *testing.T) {
	in := newInstaller(t, "Linux", "x86_64")
	in.publish("rig_linux_amd64.tar.gz")
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	cut := script[:bytes.LastIndex(script, []byte("main"))]
	cmd := exec.Command("sh")
	cmd.Stdin = bytes.NewReader(cut)
	cmd.Env = []string{"HOME=" + in.home, "PATH=" + in.path}
	cmd.Run()
	if entries, _ := os.ReadDir(in.home); len(entries) != 0 {
		t.Errorf("left %v", entries)
	}
}
