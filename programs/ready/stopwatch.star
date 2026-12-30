# Stopwatch
# a stopwatch that keeps the rounds
def start():
    return {"since": 0, "before": 0, "rounds": [], "n": 0, "at": 0}

def ran(s):
    if s["since"] == 0:
        return s["before"]
    return s["before"] + max(now()["seconds"] - s["since"], 0)

def show(s):
    page = [title("Stopwatch"), big(clock(ran(s)))]
    if s["since"]:
        page.append(grid(2, [("Stop", "stop"), ("Round", "round")]))
        page.append(every(1))
    elif ran(s) or s["rounds"]:
        page.append(grid(2, [("Go on", "go"), ("New", "new")]))
    else:
        page.append(button("Start", "go"))
    for i, one in enumerate(reversed(s["rounds"])):
        page.append(row("Round " + str(s["n"] - i), clock(one)))
    return page

def tap(s, id, said):
    if id == "go" and s["since"] == 0:
        s["since"] = now()["seconds"]
    elif id == "stop" and s["since"]:
        s["before"] = ran(s)
        s["since"] = 0
    elif id == "round" and s["since"]:
        s["rounds"] = (s["rounds"] + [max(ran(s) - s["at"], 0)])[-5:]
        s["at"] = ran(s)
        s["n"] += 1
    elif id == "new" and s["since"] == 0:
        s.update(start())

def time(s):
    pass
