#!/usr/bin/env python3
"""The exam for the model that looks after a device: exam.py URL [--turns N] [--show]

Each situation has one right answer. The answers are shuffled, so that a model
that always says "A" gets a quarter of them. URL is a llama-server.
"""
import argparse, json, os, random, time, urllib.request

p = argparse.ArgumentParser()
p.add_argument("url"); p.add_argument("--turns", type=int, default=3); p.add_argument("--show", action="store_true")
p.add_argument("--only", type=int, default=0, help="only the first N situations"); p.add_argument("--model", default="")
a = p.parse_args()
topic, tasks, s = "", [], None
for l in open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "exam.txt")):
    l = l.strip()
    if not l or l.startswith("#"): continue
    if l.startswith("= "): topic = l[2:]
    elif s is None: s = l
    else: tasks.append((topic, s, [x.strip() for x in l.split(" | ")])); s = None
if a.only: tasks = random.Random(1).sample(tasks, a.only)
SYSTEM = "You are the agent of BytesOS, an operating system that starts and repairs computers and looks after the devices of a house. You work carefully, never break anything, and never write to a disk without the owner's yes. Choose the best next step. Answer with its letter only."
right, count, first, t0 = {}, {}, {}, time.time()
words = secs = 0
for turn in range(a.turns):
    r = random.Random(turn)
    for n, (topic, s, answers) in enumerate(tasks):
        order = answers[:]; r.shuffle(order)
        ask = s + "\n\n" + "\n".join(f"{'ABCDEF'[i]}) {x}" for i, x in enumerate(order))
        body = {"messages": [{"role": "system", "content": SYSTEM}, {"role": "user", "content": ask}], "temperature": 0, "max_tokens": 8,
                "chat_template_kwargs": {"enable_thinking": False}}
        if a.model: body["model"] = a.model
        else: body.update(grammar='root ::= [A-D]', cache_prompt=True)
        q = urllib.request.Request(a.url + "/v1/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"})
        d = json.load(urllib.request.urlopen(q, timeout=300))
        got = (d["choices"][0]["message"]["content"] or "").strip()[:1]
        ok = got == "ABCDEF"[order.index(answers[0])]
        right[topic] = right.get(topic, 0) + ok; count[topic] = count.get(topic, 0) + 1; first.setdefault(n, []).append(ok)
        t = d.get("timings", {}); words += t.get("prompt_n", 0) + t.get("predicted_n", 0); secs += (t.get("prompt_ms", 0) + t.get("predicted_ms", 0)) / 1000
        if a.show and not ok: print("wrong:", s[:90], "->", order["ABCDEF".index(got)][:70] if got in "ABCD" and got else repr(got))
total = sum(count.values())
print(" ".join(f"{t} {100 * right[t] // count[t]} %" for t in count))
print(f"right {sum(right.values())} of {total} ({100 * sum(right.values()) / total:.0f} %), always right in every order: {sum(all(v) for v in first.values())} of {len(tasks)}, {time.time() - t0:.0f} s" + (f", {words / secs:.1f} word pieces a second" if secs else ""))
