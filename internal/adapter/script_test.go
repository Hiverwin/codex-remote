package adapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPythonScriptCompiles(t *testing.T) {
	t.Parallel()

	if !strings.Contains(PythonScript, "CONNECT") {
		t.Fatal("adapter script does not implement HTTP CONNECT")
	}
	path := filepath.Join(t.TempDir(), "adapter.py")
	if err := os.WriteFile(path, []byte(PythonScript), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "-m", "py_compile", path)
	cmd.Env = append(os.Environ(), "PYTHONPYCACHEPREFIX="+filepath.Join(t.TempDir(), "pycache"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python script does not compile: %v\n%s", err, output)
	}
}

func TestPythonAdapterConnectsThroughSOCKS5(t *testing.T) {
	dir := t.TempDir()
	adapterPath := filepath.Join(dir, "adapter.py")
	if err := os.WriteFile(adapterPath, []byte(PythonScript), 0o600); err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(dir, "test_adapter.py")
	if err := os.WriteFile(testPath, []byte(pythonHandshakeTest), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", testPath, adapterPath)
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("SOCKS5 handshake test failed: %v\n%s", err, output)
	}
}

const pythonHandshakeTest = `
import importlib.util, socket, struct, sys, threading
spec = importlib.util.spec_from_file_location("adapter", sys.argv[1])
adapter = importlib.util.module_from_spec(spec)
spec.loader.exec_module(adapter)
client, server = socket.socketpair()
seen = []
def exact(sock, size):
    data = b""
    while len(data) < size:
        data += sock.recv(size - len(data))
    return data
def fake_socks():
    assert exact(server, 3) == b"\x05\x01\x00"
    server.sendall(b"\x05\x00")
    assert exact(server, 4) == b"\x05\x01\x00\x03"
    size = exact(server, 1)[0]
    host = exact(server, size).decode()
    port = struct.unpack("!H", exact(server, 2))[0]
    seen.append((host, port))
    server.sendall(b"\x05\x00\x00\x01\x7f\x00\x00\x01\x00\x00")
thread = threading.Thread(target=fake_socks)
thread.start()
adapter.socket.create_connection = lambda *args, **kwargs: client
result = adapter.socks_connect(("unused", 1), "api.openai.com", 443)
thread.join()
assert seen == [("api.openai.com", 443)]
result.close()
server.close()
`
