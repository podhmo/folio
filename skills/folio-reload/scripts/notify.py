"""Notify a local folio instance of saved paths. Python 3, standard library only."""
import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import socket
import stat
import sys


def batches(cwd, paths):
    # Match POST /reload's limits including JSON escaping and the cwd.
    prefix = b'{"cwd":' + json.dumps(str(cwd)).encode() + b',"paths":['
    batch = bytearray(prefix)
    count = 0
    for path in dict.fromkeys(paths):
        item = json.dumps(path).encode()
        if len(prefix) + len(item) + 2 > 65536:
            raise ValueError("cwd or path too long for folio")
        if count == 1000 or len(batch) + len(item) + 3 > 65536:
            yield bytes(batch) + b']}'
            batch = bytearray(prefix)
            count = 0
        if count:
            batch.extend(b',')
        batch.extend(item)
        count += 1
    if count:
        yield bytes(batch) + b']}'


class AgentConnection(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__("localhost", timeout=5)
        self.path = path

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(str(self.path))


def agent_socket(cwd):
    if sys.platform not in ("linux", "darwin"):
        sys.exit("set FOLIO_PORT and FOLIO_RELOAD_TOKEN on this platform")
    uid = os.geteuid()
    directory = Path(f"/tmp/folio-{uid}")
    missing = "no local folio agent found; start folio --agent in the project root"
    try:
        info = directory.lstat()
    except FileNotFoundError:
        sys.exit(missing)
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != uid or info.st_mode & 0o077:
        sys.exit("unsafe folio agent directory")
    for root in (cwd, *cwd.parents):
        key = hashlib.sha256(os.fsencode(root)).hexdigest()[:32]
        path = directory / (key + ".sock")
        try:
            info = path.lstat()
        except FileNotFoundError:
            continue
        if not stat.S_ISSOCK(info.st_mode) or info.st_uid != uid:
            sys.exit("unsafe folio agent socket")
        return path
    sys.exit(missing)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cwd", type=Path, default=Path.cwd(), help="base for relative paths")
    parser.add_argument("paths", nargs="+")
    args = parser.parse_args()
    if not args.cwd.is_dir():
        parser.error("--cwd must be an existing directory")
    paths = []
    for name in args.paths:
        path = Path(name)
        if not path.parts or path.is_absolute() or ".." in path.parts or "\\" in name:
            parser.error("use file paths relative to --cwd without '..'")
        paths.append(path.as_posix())

    cwd = args.cwd.resolve()
    headers = {"Content-Type": "application/json"}
    port = os.getenv("FOLIO_PORT", "")
    token = os.getenv("FOLIO_RELOAD_TOKEN", "")
    if port or token:
        if not port.isdecimal() or len(port) > 5 or not 1 <= int(port) <= 65535:
            parser.error("set FOLIO_PORT to the local folio port (1-65535)")
        if not token or not token.isascii() or not token.isprintable():
            parser.error("set FOLIO_RELOAD_TOKEN to the server's notification token")
        headers["Authorization"] = "Bearer " + token
    else:
        endpoint = agent_socket(cwd)

    for data in batches(cwd, paths):
        # Direct connection. Never forward credentials to a proxy or redirect.
        conn = (http.client.HTTPConnection("127.0.0.1", int(port), timeout=5)
                if port else AgentConnection(endpoint))
        try:
            conn.request("POST", "/reload", data, headers)
            status = conn.getresponse().status
        finally:
            conn.close()
        if status != 202:
            sys.exit(f"folio reload failed (HTTP {status})")
        print("folio reload accepted (HTTP 202)")


if __name__ == "__main__":
    try:
        main()
    except (OSError, http.client.HTTPException, ValueError):
        sys.exit("folio reload failed. Check the local server, notification settings and batch size.")
