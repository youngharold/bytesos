# List
# a list for shopping or things to do, where I tick off what is done
most = 60

def start():
    return {"all": [], "done": [], "next": 1}

def show(s):
    page = [title("List")]
    if len(s["all"]) < most:
        page.append(field("Add something", "add"))
    else:
        page.append(text("It is full. Tick something off first"))
    if not s["all"] and not s["done"]:
        page.append(text("Nothing is on it"))
    for name, nr in s["all"]:
        page.append(row(name, "", "do " + str(nr)))
    for name, nr in s["done"]:
        page.append(row(name, "done", "no " + str(nr)))
    if s["done"]:
        page.append(button("Clear what is done", "clear"))
    return page

def move(s, a, b, nr):
    s[b] += [e for e in s[a] if e[1] == nr]
    s[a] = [e for e in s[a] if e[1] != nr]

# A comma between two digits belongs to the number
def parts(said):
    all = []
    for one in said.split(","):
        if all and all[-1][-1:].isdigit() and one[:1].isdigit():
            all[-1] += "," + one
        else:
            all.append(one)
    return all

def tap(s, id, said):
    if id == "add":
        for one in parts(said):
            one = one.strip()
            if one and len(s["all"]) < most:
                s["all"].append([one, s["next"]])
                s["next"] += 1
    elif id == "clear":
        s["done"] = []
    elif id.startswith("do "):
        move(s, "all", "done", int(id[3:]))
        s["done"] = s["done"][-30:]    # the oldest ones go by themselves
    elif len(s["all"]) < most:
        move(s, "done", "all", int(id[3:]))
