"""Black-box startup and drain checks. Only signal the process started here."""
import json
import os
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

binary = sys.argv[1]
with socket.socket() as probe:
    probe.bind(("127.0.0.1", 0))
    address = "127.0.0.1:%d" % probe.getsockname()[1]
env = {**os.environ, "KNOWFLOW_HTTP_ADDR": address, "GIN_MODE": "release",
       "KNOWFLOW_DRAIN_DELAY": "1s", "KNOWFLOW_STORE": "memory"}
bad = subprocess.run([binary], env={**env, "KNOWFLOW_READ_TIMEOUT": "oops"},
                     capture_output=True, timeout=5)
assert bad.returncode == 1 and b"config.invalid" in bad.stdout
assert b"http.listening" not in bad.stdout and b"oops" not in bad.stdout


def check(path, status, data=None):
    req = urllib.request.Request("http://" + address + path, data=data,
                                 headers={"Content-Type": "application/json"})
    try:
        resp = urllib.request.urlopen(req, timeout=2)
    except urllib.error.HTTPError as exc:
        resp = exc
    with resp:
        assert resp.status == status and resp.headers["X-Request-ID"], resp.status
        return json.load(resp)


with subprocess.Popen([binary, "-demo-user", "alice"], env=env,
                      stdout=subprocess.PIPE, text=True) as api:
    try:
        for _ in range(100):
            try:
                check("/readyz", 200)
                break
            except urllib.error.URLError:
                time.sleep(0.02)
        else:
            raise RuntimeError("API failed to become ready")
        assert check("/api/v1/usernames/availability?username=alice", 200)["available"] is False
        api.send_signal(signal.SIGTERM)
        for line in api.stdout:
            if json.loads(line)["msg"] == "http.draining":
                break
        check("/livez", 200)
        check("/readyz", 503)
        check("/api/v1/users", 503, b'{"username":"bob"}')
        assert api.wait(timeout=5) == 0 and "http.stopped" in api.stdout.read()
    finally:
        if api.poll() is None:
            api.kill()
print("PASS: invalid config, custom address, demo user, SIGTERM, drain 200/503/503, exit 0")
