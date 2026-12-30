# Dice
# throw one die or more, or a coin
def start():
    return {"n": 1, "last": [], "coin": ""}

def show(s):
    page = [title("Dice")]
    if s["coin"]:
        page.append(big(s["coin"]))
    elif s["last"]:
        page.append(big("  ".join([str(d) for d in s["last"]])))
    else:
        page.append(text("How many dice?"))
    if len(s["last"]) > 1:
        page.append(text("Together " + str(sum(s["last"]))))
    page.append(grid(3, [(str(n), "d" + str(n)) for n in range(1, 7)]))
    page.append(button("Coin", "coin"))
    return page

def tap(s, id, said):
    s["coin"] = ""
    s["last"] = []
    if id == "coin":
        s["coin"] = ("Heads", "Tails")[random(2)]
    else:
        s["last"] = [random(6) + 1 for _ in range(int(id[1:]))]
