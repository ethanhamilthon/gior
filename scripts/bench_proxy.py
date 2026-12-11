"""Local, streaming HTTP reverse proxy for the Responses benchmark."""
import argparse
from contextlib import closing
import hmac
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import sqlite3
import threading
import time
import uuid
from urllib.parse import urlsplit

MODEL = "gpt-6-luna"
EFFORT = "low"
ROUTE = re.compile(r"/(?:models(?:/[A-Za-z0-9_:-][A-Za-z0-9_.:-]*)?|responses(?:/[A-Za-z0-9_-]+(?:/(?:cancel|input_items))?)?)")
HOP = {"connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te",
       "trailer", "transfer-encoding", "upgrade", "host", "content-length"}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--port", type=int, default=18765)
    p.add_argument("--provider", default="cpa")
    p.add_argument("--db", type=Path, default=Path.home() / ".gior/gior.db")
    p.add_argument("--token-file", type=Path, required=True)
    p.add_argument("--metrics", type=Path)
    p.add_argument("--per-run-metrics", type=Path)
    a = p.parse_args()
    lock = threading.Lock()

    def log(entry):
        paths = [a.metrics] if a.metrics else []
        if a.per_run_metrics and entry.get("run"):
            paths.append(a.per_run_metrics / (entry["run"] + ".jsonl"))
        line = json.dumps(entry) + "\n"
        with lock:
            for path in paths:
                with path.open("a", encoding="utf-8") as f:
                    f.write(line)
    if a.per_run_metrics:
        a.per_run_metrics.mkdir(parents=True, exist_ok=True)
    token = a.token_file.read_text().strip()
    if not token.isascii() or len(token) < 32:
        p.error("use an ASCII token of at least 32 characters")
    with closing(sqlite3.connect(a.db.resolve().as_uri() + "?mode=ro", uri=True)) as db:
        provider = db.execute("SELECT base,key,proto,headers FROM providers WHERE name=?", (a.provider,)).fetchone()
    if not provider or provider[2] != "responses":
        p.error("no such Responses provider")
    base, key, _, extra = provider
    upstream = urlsplit(base or "https://api.openai.com/v1")
    if upstream.scheme not in {"http", "https"} or not upstream.hostname or upstream.query or upstream.fragment or upstream.username:
        p.error("invalid provider base URL")
    if key and key.startswith("$"):
        key = os.environ.get(key[1:])
    if not key:
        p.error("provider credential unavailable")
    upstream_headers = {"Authorization": "Bearer " + key, **json.loads(extra)}
    connection = http.client.HTTPSConnection if upstream.scheme == "https" else http.client.HTTPConnection

    class Proxy(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def reject(self, code, message):
            body = json.dumps({"error": {"type": "benchmark_proxy_error", "message": message}}).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def forward(self):
            self.connection.settimeout(60)
            auth = self.headers.get("Authorization", "").encode("utf-8")
            if not hmac.compare_digest(auth, ("Bearer " + token).encode()):
                return self.reject(401, "Missing or invalid local bearer token")
            wire = self.path
            tag = re.match(r"^/run/([a-zA-Z0-9_-]{1,80})(?=/)", wire)
            run = tag[1] if tag else None
            if tag:
                wire = wire[tag.end():]
            path = wire.partition("?")[0]
            if not path.startswith("/v1/") or not ROUTE.fullmatch(path[3:]):
                return self.reject(404, "Unknown Responses route")
            # Accept standard SDK requests with a bounded Content-Length.
            if self.headers.get("Transfer-Encoding") or len(self.headers.get_all("Content-Length", [])) > 1:
                return self.reject(400, "Expected one Content-Length")
            size = self.headers.get("Content-Length", "0")
            if not size.isdecimal() or len(size) > 9 or int(size) > 16 * 1024**2:
                return self.reject(413, "Request body too large")
            sent = False
            metric = None
            started = time.monotonic()
            response_buffer = b""

            def observe(data):
                try:
                    obj = json.loads(data)
                    response = obj.get("response", obj)
                    if isinstance(response.get("usage"), dict):
                        metric.update(usage=response["usage"], response_id=response.get("id"))
                    if "output" in response:
                        metric["output_types"] = [x.get("type") for x in response["output"]]
                        metric["response_status"] = response.get("status")
                        metric["reported_model"] = response.get("model")
                    if obj.get("type", "").startswith("response.output_text.delta"):
                        metric.setdefault("first_text_ms", round((time.monotonic() - started) * 1000))
                except (AttributeError, ValueError, TypeError):
                    pass

            try:
                body = self.rfile.read(int(size)) if int(size) else None
                if self.command == "POST" and path == "/v1/responses":
                    try:
                        doc = json.loads(body or b"")
                        if not isinstance(doc, dict) or not isinstance(doc.get("reasoning", {}), dict):
                            raise ValueError
                    except ValueError:
                        return self.reject(400, "Expected a Responses JSON object")
                    if doc.get("model") != MODEL:
                        return self.reject(400, "Benchmark model must be " + MODEL)
                    requested_effort = doc.get("reasoning", {}).get("effort")
                    doc.setdefault("reasoning", {})["effort"] = EFFORT
                    body = json.dumps(doc, ensure_ascii=False).encode()
                    metric = dict(run=run, request_id=uuid.uuid4().hex, ts=time.time(), stream=doc.get("stream") is True,
                                  request_bytes=len(body), tools=len(doc.get("tools") or []),
                                  requested_effort=requested_effort == EFFORT, effort=EFFORT)
                    log({**metric, "event": "start"})
                headers = {name: self.headers[name] for name in ("Content-Type", "Accept", "Idempotency-Key", "Last-Event-ID", "OpenAI-Beta") if name in self.headers}
                headers.update(upstream_headers)
                headers["Accept-Encoding"] = "identity"
                with closing(connection(upstream.hostname, upstream.port, timeout=300)) as client:
                    client.request(self.command, upstream.path.rstrip("/") + wire[3:], body=body, headers=headers)
                    with client.getresponse() as res:
                        if metric is not None:
                            metric.update(http_status=res.status, headers_ms=round((time.monotonic() - started) * 1000))
                        self.send_response_only(res.status)
                        blocked = HOP | {h.strip().lower() for h in res.headers.get("Connection", "").split(",")}
                        for name, value in res.getheaders():
                            if name.lower() not in blocked | {"set-cookie", "location"}:
                                self.send_header(name, value)
                        self.send_header("Connection", "close")
                        self.end_headers()
                        sent = True
                        while chunk := res.read1(65536):
                            if metric is not None:
                                metric.setdefault("first_bytes_ms", round((time.monotonic() - started) * 1000))
                                metric["response_bytes"] = metric.get("response_bytes", 0) + len(chunk)
                                response_buffer += chunk
                                if "text/event-stream" in res.headers.get("Content-Type", ""):
                                    *lines, response_buffer = response_buffer.split(b"\n")
                                    for line in lines:
                                        if line.startswith(b"data:"):
                                            observe(line[5:])
                                if len(response_buffer) > 16 * 1024**2:
                                    response_buffer = b""
                            self.wfile.write(chunk)
                            self.wfile.flush()
                        if metric is not None and response_buffer:
                            observe(response_buffer)
            except (OSError, http.client.HTTPException, ValueError) as exc:
                if metric is not None:
                    metric["transport_error"] = type(exc).__name__
                if not sent:
                    self.reject(502, "Upstream connection failed")
            finally:
                if metric is not None:
                    log({**metric, "event": "end", "elapsed_ms": round((time.monotonic() - started) * 1000)})

        do_GET = do_POST = do_DELETE = forward

    with ThreadingHTTPServer(("127.0.0.1", a.port), Proxy) as server:
        print(f"Listening on 127.0.0.1:{server.server_port}", flush=True)
        server.serve_forever()


if __name__ == "__main__":
    main()
