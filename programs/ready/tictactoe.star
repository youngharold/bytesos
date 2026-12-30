# Three in a row
# a game of three in a row against the device
lines = [(0, 1, 2), (3, 4, 5), (6, 7, 8), (0, 3, 6), (1, 4, 7), (2, 5, 8), (0, 4, 8), (2, 4, 6)]

def start():
    return {"b": [""] * 9, "you": 0, "me": 0, "begin": True}

def won(b, who):
    return any([b[x] == who and b[y] == who and b[z] == who for x, y, z in lines])

def over(b):
    return won(b, "X") or won(b, "O") or "" not in b

def show(s):
    b = s["b"]
    say = "You are X"
    if won(b, "X"):
        say = "You have won"
    elif won(b, "O"):
        say = "I have won"
    elif "" not in b:
        say = "Nobody has won"
    page = [title("Three in a row"), text(say), grid(3, [(b[i], "" if b[i] or over(b) else str(i)) for i in range(9)])]
    if over(b):
        page.append(button("Once more", "new"))
    page.append(row("You " + str(s["you"]), "I " + str(s["me"])))
    return page

def free(b):
    return [i for i in range(9) if b[i] == ""]

# How good it is for O when this one is next: 1 won, -1 lost
def worth(b, who):
    if won(b, "O"):
        return 1
    if won(b, "X"):
        return -1
    best = None
    for i in free(b):
        b[i] = who
        n = worth(b, "X" if who == "O" else "O")
        b[i] = ""
        if n == (1 if who == "O" else -1):
            return n
        if best == None or n == 0:
            best = n
    return best or 0

def move(b):
    all = free(b)
    if len(all) >= 8:
        good = [4] if b[4] == "" and len(all) == 8 else [0, 2, 6, 8]
        return good[random(len(good))]
    good, top = [], -2
    for i in all:
        b[i] = "O"
        n = worth(b, "X")
        b[i] = ""
        if n > top:
            good, top = [], n
        if n == top:
            good.append(i)
    return good[random(len(good))]

def tap(s, id, said):
    b = s["b"]
    if id == "new":
        s["b"] = [""] * 9
        s["begin"] = not s["begin"]
        if not s["begin"]:
            s["b"][move(s["b"])] = "O"
        return
    if over(b) or b[int(id)]:
        return
    b[int(id)] = "X"
    if not over(b):
        b[move(b)] = "O"
    if won(b, "X"):
        s["you"] += 1
    elif won(b, "O"):
        s["me"] += 1
