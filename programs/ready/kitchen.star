# Kitchen units
# cups, spoons, ounces and degrees for a recipe from another country
units = [("cup", "ml", 236.588), ("tbsp", "ml", 14.787), ("tsp", "ml", 4.929), ("fl oz", "ml", 29.574), ("oz", "g", 28.35), ("lb", "g", 453.592), ("F", "C", 0)]

def start():
    return {"n": 1, "say": "1", "unit": 0, "back": False, "why": ""}

def short(t):
    return t.rstrip("0").rstrip(".") if "." in t else t

def nice(x):
    return short(fixed(x, 0 if abs(x) >= 20 else 2 if abs(x) >= 0.1 else 4))

def result(s):
    n, f = s["n"], units[s["unit"]][2]
    if f == 0:
        return n * 9 / 5 + 32 if s["back"] else (n - 32) * 5 / 9
    return n / f if s["back"] else n * f

# "2", "0.5", "1/2", "1 1/2" and "2 500"
def amount(said):
    p, whole = said.split(), 0
    if len(p) == 2 and "/" in p[1]:
        whole = number(p.pop(0), None)
    elif [one for one in p[1:] if len(one) != 3]:
        return None
    a, line, b = "".join(p).partition("/")
    a, b = number(a, None), number(b, None) if line else 1
    if a == None or whole == None or not b:
        return None
    return min(max(whole + a / b, -1000), 100000)

def show(s):
    a, b, _ = units[s["unit"]]
    if s["back"]:
        a, b = b, a
    page = [title("Kitchen units"), text(s["say"] + " " + a + " is"), big(nice(result(s)) + " " + b), field("How much", "n")]
    if s["why"]:
        page.append(text(s["why"]))
    return page + [grid(4, [(u[0], "u" + str(i)) for i, u in enumerate(units)]), button("The other way", "back")]

def tap(s, id, said):
    s["why"] = ""
    if id == "n":
        n = amount(said)
        if n == None:
            s["why"] = "Write it like 2, 0.5 or 1 1/2."
        else:
            s["n"], s["say"] = n, short(fixed(n, 4))
    elif id == "back":
        s["n"] = result(s)
        s["say"] = nice(s["n"])
        s["back"] = not s["back"]
    else:
        s["unit"] = int(id[1:])
