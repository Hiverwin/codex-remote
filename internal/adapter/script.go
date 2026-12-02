package adapter

// PythonScript is installed on the remote host. It deliberately supports only
// HTTP CONNECT because Codex and the installers use HTTPS. The listener is
// restricted to loopback and the upstream connection uses SOCKS5 remote DNS.
const PythonScript = `#!/usr/bin/env python3
import argparse
import ipaddress
import select
import socket
import socketserver
import struct

def split_address(value):
    if value.startswith("["):
        host, rest = value[1:].split("]", 1)
        return host, int(rest.lstrip(":"))
    host, port = value.rsplit(":", 1)
    return host, int(port)

def recv_exact(sock, size):
    data = b""
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise OSError("unexpected EOF from SOCKS5 server")
        data += chunk
    return data

def socks_connect(proxy_address, target_host, target_port):
    sock = socket.create_connection(proxy_address, timeout=15)
    sock.sendall(b"\x05\x01\x00")
    if recv_exact(sock, 2) != b"\x05\x00":
        raise OSError("SOCKS5 server rejected no-auth negotiation")
    try:
        packed = socket.inet_pton(socket.AF_INET, target_host)
        address = b"\x01" + packed
    except OSError:
        try:
            packed = socket.inet_pton(socket.AF_INET6, target_host)
            address = b"\x04" + packed
        except OSError:
            encoded = target_host.encode("idna")
            if len(encoded) > 255:
                raise OSError("target hostname is too long")
            address = b"\x03" + bytes([len(encoded)]) + encoded
    sock.sendall(b"\x05\x01\x00" + address + struct.pack("!H", target_port))
    reply = recv_exact(sock, 4)
    if reply[0] != 5 or reply[1] != 0:
        raise OSError("SOCKS5 connect failed with code %d" % reply[1])
    if reply[3] == 1:
        recv_exact(sock, 4)
    elif reply[3] == 4:
        recv_exact(sock, 16)
    elif reply[3] == 3:
        recv_exact(sock, recv_exact(sock, 1)[0])
    else:
        raise OSError("invalid SOCKS5 address type")
    recv_exact(sock, 2)
    sock.settimeout(None)
    return sock

def relay(left, right):
    sockets = [left, right]
    while sockets:
        readable, _, _ = select.select(sockets, [], [], 60)
        if not readable:
            continue
        for source in readable:
            data = source.recv(65536)
            if not data:
                return
            destination = right if source is left else left
            destination.sendall(data)

class ConnectHandler(socketserver.StreamRequestHandler):
    def handle(self):
        upstream = None
        try:
            line = self.rfile.readline(65537)
            parts = line.decode("iso-8859-1").strip().split()
            if len(parts) != 3 or parts[0].upper() != "CONNECT":
                self.wfile.write(b"HTTP/1.1 405 Method Not Allowed\r\nConnection: close\r\n\r\n")
                return
            while True:
                header = self.rfile.readline(65537)
                if header in (b"\r\n", b"\n", b""):
                    break
            target = split_address(parts[1])
            upstream = socks_connect(self.server.socks_address, target[0], target[1])
            self.wfile.write(b"HTTP/1.1 200 Connection Established\r\n\r\n")
            self.wfile.flush()
            relay(self.connection, upstream)
        except Exception:
            try:
                self.wfile.write(b"HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
                self.wfile.flush()
            except Exception:
                pass
        finally:
            if upstream is not None:
                upstream.close()

class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

def main():
    parser = argparse.ArgumentParser(description="Loopback HTTP CONNECT to SOCKS5 adapter")
    parser.add_argument("--listen", default="127.0.0.1:17891")
    parser.add_argument("--socks", default="127.0.0.1:17890")
    args = parser.parse_args()
    listen = split_address(args.listen)
    socks = split_address(args.socks)
    if not ipaddress.ip_address(listen[0]).is_loopback:
        raise SystemExit("refusing to listen on a non-loopback address")
    with Server(listen, ConnectHandler) as server:
        server.socks_address = socks
        server.serve_forever()

if __name__ == "__main__":
    main()
`
