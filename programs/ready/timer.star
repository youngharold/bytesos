# Timer
# a timer for tea, eggs or a break
def start():
    return {"set": 300, "end": 0}

def left(s):
    return max(s["end"] - now()["seconds"], 0)

def show(s):
    if s["end"] == 0:
        return [title("Timer"), big(clock(s["set"])),
                grid(4, [("- 5", "-300"), ("- 1", "-60"), ("+ 1", "60"), ("+ 5", "300")]),
                button("Start", "go")]
    if left(s) == 0:
        over = now()["seconds"] - s["end"]
        return [title("Timer"), big("Done"), text("It is over since " + clock(over)), button("OK", "stop"), every(1)]
    return [title("Timer"), big(clock(left(s))), bar(1 - left(s) / s["set"]), button("Stop", "stop"), every(1)]

def tap(s, id, said):
    if id == "go":
        s["end"] = now()["seconds"] + s["set"]
    elif id == "stop":
        s["end"] = 0
    elif s["end"] == 0:
        s["set"] = min(max(s["set"] + int(id), 60), 5940)

def time(s):
    pass
