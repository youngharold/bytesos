# Tip
# what to give in a restaurant, and what each of us pays
def start():
    return {"bill": 0, "tip": 18, "people": 2, "why": ""}

# All of it is in cents, so that nothing is lost between them
def show(s):
    page = [title("Tip"), field("The bill", "bill")]
    tip = (s["bill"] * s["tip"] + 50) // 100
    if s["why"]:
        page.append(text(s["why"]))
    if s["bill"]:
        page.append(row("The bill", fixed(s["bill"] / 100, 2)))
    page.append(row("Tip, " + str(s["tip"]) + "%", fixed(tip / 100, 2) if tip else ""))
    if s["bill"]:
        all = s["bill"] + tip
        page.append(big(fixed(all / 100, 2)))
        if s["people"] > 1:
            each = (all + s["people"] - 1) // s["people"]
            page.append(text("Each of " + str(s["people"]) + " pays " + fixed(each / 100, 2)))
    page.append(grid(4, [(str(p) + "%", "tip " + str(p)) for p in (10, 15, 18, 20)]))
    page.append(grid(3, [("- 1", "less"), (str(s["people"]) + (" people" if s["people"] > 1 else " person"), ""), ("+ 1", "more")]))
    return page

def tap(s, id, said):
    s["why"] = ""
    if id == "bill":
        n = number(said, None)
        if n == None or n < 0 or n > 1000000:
            s["why"] = "Write it like 23.50."
        else:
            s["bill"] = int(n * 100 + 0.5)
    elif id == "less":
        s["people"] = max(s["people"] - 1, 1)
    elif id == "more":
        s["people"] = min(s["people"] + 1, 50)
    elif id.startswith("tip "):
        s["tip"] = int(id[4:])
