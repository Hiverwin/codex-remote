package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCodexRuntime(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"fresh", "bare", "host_only", "empty_helper", "other_path", "missing_executor", "bad_digest"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, ".local", "bin")
			if err := os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			writeExecutable(t, filepath.Join(bin, "uname"), "#!/bin/sh\necho x86_64\n")
			release := filepath.Join(home, "download", "rust-v0.179.0")
			cli := filepath.Join(bin, "codex")
			if scenario == "fresh" {
				release = filepath.Join(home, "latest", "download")
			} else {
				writeExecutable(t, cli, "#!/bin/sh\necho codex-cli 0.179.0\n# original\n")
			}
			if scenario == "other_path" {
				writeExecutable(t, filepath.Join(home, "codex-code-mode-host"), "#!/bin/sh\nexit 0\n")
				writeExecutable(t, filepath.Join(home, "codex-exec-server"), "#!/bin/sh\nexit 0\n")
			}
			if scenario == "host_only" || scenario == "empty_helper" {
				writeExecutable(t, filepath.Join(bin, "codex-code-mode-host"), "#!/bin/sh\nexit 0\n")
			}
			if scenario == "empty_helper" {
				writeExecutable(t, filepath.Join(bin, "codex-exec-server"), "")
			}
			writePackageFixture(t, release, scenario)
			base := (&url.URL{Scheme: "file", Path: home}).String()
			script := strings.ReplaceAll(installCodexScript, "https://github.com/openai/codex/releases", base)
			cmd := exec.Command("sh", "-ec", "UPGRADE=0\n"+script)
			cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":" + home + ":/usr/bin:/bin"}
			python, err := exec.LookPath("python3")
			if err != nil {
				t.Fatal(err)
			}
			cmd.Env = append(cmd.Env, "CODEX_REMOTE_PYTHON="+python)
			out, err := cmd.CombinedOutput()
			if !bytes.Contains(out, []byte("Codex CLI")) || !bytes.Contains(out, []byte("MiB")) || !bytes.Contains(out, []byte("100%")) || bytes.Contains(out, []byte("file://")) {
				t.Fatalf("expected download progress without the URL, got %s", out)
			}
			if scenario == "missing_executor" || scenario == "bad_digest" {
				raw, readErr := os.ReadFile(cli)
				want := "missing bin/codex-exec-server"
				if scenario == "bad_digest" {
					want = "SHA-256 mismatch"
				}
				if err == nil || !bytes.Contains(out, []byte(want)) || readErr != nil || !bytes.Contains(raw, []byte("# original")) {
					t.Fatalf("broken package must leave CLI intact: %v %v %s", err, readErr, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("install failed: %v\n%s", err, out)
			}
			for _, name := range []string{"codex", "codex-code-mode-host", "codex-exec-server"} {
				info, err := os.Stat(filepath.Join(bin, name))
				if err != nil || info.Size() == 0 || info.Mode()&0111 == 0 {
					t.Errorf("missing executable %s: %v", name, err)
				}
			}
		})
	}
}

func writePackageFixture(t *testing.T, dir, scenario string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"codex", "codex-code-mode-host", "codex-exec-server"} {
		if scenario == "missing_executor" && name == "codex-exec-server" {
			continue
		}
		body := []byte("#!/bin/sh\necho codex-cli 0.179.0\n")
		if err := tw.WriteHeader(&tar.Header{Name: "./bin/" + name, Size: int64(len(body)), Mode: 0755}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	const name = "codex-package-x86_64-unknown-linux-musl.tar.gz"
	digest := sha256.Sum256(data.Bytes())
	if scenario == "bad_digest" {
		digest[0] ^= 1
	}
	if err := os.WriteFile(filepath.Join(dir, name), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codex-package_SHA256SUMS"), []byte(fmt.Sprintf("%x  %s\n", digest, name)), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRipgrepProgressSuppressesPackageLists(t *testing.T) {
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "id"), "#!/bin/sh\necho 0\n")
	writeExecutable(t, filepath.Join(bin, "apt-get"), "#!/bin/sh\necho noisy-package-list\necho apt-warning >&2\n")
	cmd := exec.Command("/bin/sh", "-ec", installRipgrepScript)
	cmd.Env = []string{"PATH=" + bin}
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("noisy-package-list")) || !bytes.Contains(out, []byte("ripgrep")) || !bytes.Contains(out, []byte("apt-warning")) {
		t.Fatalf("unexpected package progress %v: %s", err, out)
	}
}
