# Counter
# count something each day, like glasses of water or push-ups
def start():
    return {"n": 0, "day": "", "days": []}

def day():
    d = now()
    return str(d["month"]) + "/" + str(d["day"])

def turn(s):
    if s["day"] != day():
        if s["day"] and s["n"]:
            s["days"] = ([[s["day"], s["n"]]] + s["days"])[:7]
        s["day"] = day()
        s["n"] = 0

def show(s):
    n = s["n"] if s["day"] == day() else 0
    page = [title("Counter"), big(str(n)), grid(3, [("- 1", "-1"), ("+ 1", "1"), ("+ 10", "10")])]
    last = s["days"]
    if s["day"] and s["day"] != day() and s["n"]:
        last = [[s["day"], s["n"]]] + last
    for d in last[:5]:
        page.append(row(d[0], str(d[1])))
    page.append(every(60))
    return page

def tap(s, id, said):
    turn(s)
    s["n"] = min(max(s["n"] + int(id), 0), 1000000)

def time(s):
    turn(s)
