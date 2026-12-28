# Runs in the builder, see freeze-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
import computers; from computers import *
a = Computer("new"); a.on(True); a.report(); a.meet(); say(a.reach("log")[1].split("plug: ", 1)[-1][:200].splitlines()[0])
cfg = open(f"{w}/plug.img.cfg").read(); open(f"{w}/plug.img.cfg", "w").write(cfg.replace("plug.prove", "plug.prove plug.freeze"))
run("mcopy", "-o", "-i", f"{w}/plug.img@@1M", f"{w}/plug.img.cfg", "::/EFI/debian/grub.cfg")
b = Computer("old"); b.on(True)
starts = lambda c: len(set(re.findall(rb"\"id\":\"\d+-([\w-]+)\"", open(c.log, "rb").read()))) if os.path.exists(c.log) else 0  # every start has a number of its own
while time.time() < b.at + 200 and not (starts(b) > 1): time.sleep(1)
ok = starts(b) > 1; say("ok   the one that stood still started again after" if ok else "FAIL it still stands there after", f"{time.time() - b.at:.0f} s")
while time.time() < a.at + 130: time.sleep(1)
fine = starts(a) == 1 and a.reach("hello")[0] == 0; say("ok   the other one was left alone" if fine else f"FAIL the other one has {starts(a)} starts")
a.off(); b.off(); say("PASS" if ok and fine else "NOT PASSED"); os._exit(not (ok and fine))
