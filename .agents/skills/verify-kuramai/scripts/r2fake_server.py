#!/usr/bin/env python3
import argparse
import datetime
import email.utils
import http.server
import os
import pathlib
import sys
import threading
import urllib.parse
import xml.sax.saxutils


def utc_iso(ts: float) -> str:
    return datetime.datetime.fromtimestamp(ts, tz=datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000Z")


class FakeR2Server(http.server.ThreadingHTTPServer):
    allow_reuse_address = True

    def __init__(self, addr, bucket: str, access_key: str, state_dir: pathlib.Path):
        super().__init__(addr, FakeR2Handler)
        self.bucket = bucket
        self.access_key = access_key
        self.state_dir = state_dir
        self.lock = threading.Lock()
        self.state_dir.mkdir(parents=True, exist_ok=True)

    def object_path(self, key: str) -> pathlib.Path:
        norm = pathlib.PurePosixPath(key)
        if norm.is_absolute() or ".." in norm.parts:
            raise ValueError("invalid key")
        return self.state_dir.joinpath(*norm.parts)


class FakeR2Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write(f"{self.address_string()} - {fmt % args}\n")
        sys.stderr.flush()

    def send_bytes(self, code: int, body: bytes, content_type: str = "text/plain; charset=utf-8"):
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if body:
            self.wfile.write(body)

    def check_auth(self) -> bool:
        auth = self.headers.get("Authorization", "")
        amz_date = self.headers.get("X-Amz-Date", "")
        want = f"AWS4-HMAC-SHA256 Credential={self.server.access_key}/"
        if not auth.startswith(want) or not amz_date:
            self.send_bytes(403, b"AccessDenied")
            return False
        return True

    def parse_key(self):
        parsed = urllib.parse.urlsplit(self.path)
        prefix = f"/{self.server.bucket}/"
        if not parsed.path.startswith(prefix):
            self.send_bytes(404, b"NoSuchBucket")
            return None, None
        key = urllib.parse.unquote(parsed.path[len(prefix):])
        query = urllib.parse.parse_qs(parsed.query)
        return key, query

    def do_GET(self):
        if self.path == "/_health":
            self.send_bytes(200, b"ok")
            return
        if not self.check_auth():
            return
        key, query = self.parse_key()
        if key is None:
            return
        with self.server.lock:
            if key == "" and query.get("list-type") == ["2"]:
                self.handle_list(query)
                return
            try:
                path = self.server.object_path(key)
            except ValueError:
                self.send_bytes(400, b"InvalidKey")
                return
            if not path.is_file():
                self.send_bytes(404, b"NoSuchKey")
                return
            data = path.read_bytes()
        self.send_bytes(200, data, "application/octet-stream")

    def handle_list(self, query):
        prefix = (query.get("prefix") or [""])[0]
        cursor = (query.get("continuation-token") or query.get("start-after") or [""])[0]
        items = []
        for root, _, files in os.walk(self.server.state_dir):
            for fname in files:
                full = pathlib.Path(root) / fname
                rel = full.relative_to(self.server.state_dir).as_posix()
                if not rel.startswith(prefix):
                    continue
                if cursor and rel <= cursor:
                    continue
                st = full.stat()
                items.append((rel, st.st_mtime, st.st_size))
        items.sort(key=lambda x: x[0])
        parts = ['<ListBucketResult>']
        for rel, mtime, size in items:
            esc = xml.sax.saxutils.escape(rel)
            parts.append(
                f"<Contents><Key>{esc}</Key>"
                f"<LastModified>{utc_iso(mtime)}</LastModified>"
                f"<Size>{size}</Size></Contents>"
            )
        parts.append("<IsTruncated>false</IsTruncated></ListBucketResult>")
        body = "".join(parts).encode("utf-8")
        self.send_bytes(200, body, "application/xml")

    def do_PUT(self):
        if not self.check_auth():
            return
        key, _ = self.parse_key()
        if key is None:
            return
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length) if length > 0 else b""
        with self.server.lock:
            try:
                path = self.server.object_path(key)
            except ValueError:
                self.send_bytes(400, b"InvalidKey")
                return
            if self.headers.get("If-None-Match") == "*" and path.exists():
                self.send_bytes(412, b"PreconditionFailed")
                return
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
        self.send_bytes(200, b"")

    def do_DELETE(self):
        if not self.check_auth():
            return
        key, _ = self.parse_key()
        if key is None:
            return
        with self.server.lock:
            try:
                path = self.server.object_path(key)
            except ValueError:
                self.send_bytes(400, b"InvalidKey")
                return
            if path.is_file():
                path.unlink()
        self.send_bytes(204, b"")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--bucket", required=True)
    parser.add_argument("--access-key", required=True)
    parser.add_argument("--state-dir", required=True)
    parser.add_argument("--ready-file", required=True)
    args = parser.parse_args()

    srv = FakeR2Server(("127.0.0.1", 0), args.bucket, args.access_key, pathlib.Path(args.state_dir))
    host, port = srv.server_address
    url = f"http://{host}:{port}"
    ready = pathlib.Path(args.ready_file)
    tmp = ready.with_suffix(".tmp")
    tmp.write_text(url + "\n", encoding="utf-8")
    tmp.replace(ready)
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        srv.server_close()


if __name__ == "__main__":
    main()
