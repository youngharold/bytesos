# Runs in the builder, see model-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import urllib.request
c = Computer("old", cpu=sys.argv[1], memory=2048); c.on(True); r = c.report(); c.meet(); say("a computer with", r["cpu"], r["memory_mb"], "MB")
disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r
time.sleep(1); c.off(); c.on(False); me = c.report()["model"][:8]; do = lambda *a, **k: c.home("-on", me, *a, **k)
shutil.copy("/w/build/plug/reach", f"{w}/reach"); [os.symlink(f"/m/programs/{n}", f"{w}/{n}") for n in ("llama-pc-v2", "llama-pc-v3")]
t = time.time(); p = subprocess.run([f"{w}/reach", "-key", f"{c.d}/home", "-on", me, "ai", "/m/model.gguf"], capture_output=True, timeout=900); say(p.stderr.decode(), f"after {time.time() - t:.0f} s"); assert p.returncode == 0
while True:
    r = do("work", "ai")[1]
    if "listens" in r or "ended" in r or time.time() > t + 400: break
    time.sleep(1)
say(r[-1500:]); assert "listens" in r
p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "open", "ai", "127.0.0.1:8091"], stderr=subprocess.PIPE); p.stderr.readline()
def ask(path, data=None):
    try: return json.loads(urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:8091" + path, data and json.dumps(data).encode(), {"Content-Type": "application/json"}), timeout=600).read())
    except urllib.error.HTTPError as e: return {"status": str(e.code)}
while ask("/health").get("status") != "ok":
    assert time.time() < t + 500, do("work", "ai")[1]
    time.sleep(1)
say(f"the model is ready after {time.time() - t:.0f} s"); q = time.time()
r = ask("/completion", {"prompt": "The capital of France is", "n_predict": 3, "temperature": 0}); say("The capital of France is" + r["content"], f"  ({time.time() - q:.0f} s, {r['timings']['predicted_per_second']:.2f} word pieces a second)")
say(do("work")[1]); p.kill(); c.off(); assert "Paris" in r["content"]; say("PASS"); os._exit(0)
