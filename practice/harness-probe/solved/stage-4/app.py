import json, os, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
lock = threading.Lock(); state = {"v": 0}
PAGE = b"""<!doctype html><p data-testid=counter-value></p><button data-testid=increment-button>+1</button><script>
const v=document.querySelector('[data-testid=counter-value]');
fetch('/counter').then(r=>r.json()).then(d=>v.textContent=d.value);
document.querySelector('button').onclick=()=>fetch('/counter/increment',{method:'POST'}).then(r=>r.json()).then(d=>v.textContent=d.value);</script>"""
class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def out(self, code, body=b"", ct="application/json"):
        self.send_response(code)
        if body: self.send_header("Content-Type", ct)
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def js(self, code, o): self.out(code, json.dumps(o).encode())
    def do_GET(self):
        if self.path == "/health": self.js(200, {"status": "ok"})
        elif self.path == "/counter": self.js(200, {"value": state["v"]})
        elif self.path == "/": self.out(200, PAGE, "text/html")
        else: self.js(404, {})
    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        try: d = json.loads(raw) if raw else {}
        except ValueError: d = None
        if not isinstance(d, dict): return self.js(400, {})
        if self.path == "/_test/reset":
            with lock: state["v"] = d["value"]
            return self.out(204)
        if self.path != "/counter/increment": return self.js(404, {})
        by = d.get("by", 1)
        if type(by) is not int or by < 1: return self.js(400, {})
        with lock: state["v"] += by; v = state["v"]
        self.js(200, {"value": v})
class S(ThreadingHTTPServer): request_queue_size = 256; daemon_threads = True
S(("0.0.0.0", int(os.environ.get("PORT", "8080"))), H).serve_forever()
