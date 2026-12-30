# Days until
# how many days until a birthday, a holiday or a trip
months = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"]

def start():
    return {"all": [], "name": "", "why": "", "next": 1}

def number_of(y, m, d):
    if m <= 2:
        y -= 1
        m += 12
    return 365 * y + y // 4 - y // 100 + y // 400 + (153 * m - 457) // 5 + d

def is_day(y, m, d):
    if m == 2 and d == 29:
        return y % 4 == 0 and (y % 100 != 0 or y % 400 == 0)
    return 1 <= m and m <= 12 and 1 <= d and d <= [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1]

# Without a year it comes again each year. With one it can be over, and then this is less than 0
def until(y, m, d):
    t = now()
    today = number_of(t["year"], t["month"], t["day"])
    if y:
        return number_of(y, m, d) - today
    for y in range(t["year"], t["year"] + 9):
        if is_day(y, m, d) and number_of(y, m, d) >= today:
            return number_of(y, m, d) - today
    return 0

# "12/24", "24.12.", "Dec 24", "24 December 2028": what can only be the day is the day
def day_of(said):
    said = said.lower()
    for c in "/.-,".elems():
        said = said.replace(c, " ")
    m, n = 0, []
    for p in said.split():
        if p[:3] in months:
            m = months.index(p[:3]) + 1
        elif p.isdigit():
            n.append(int(p))
    if m == 0 and len(n) >= 2:
        if n[0] > 12:
            n = [n[1], n[0]] + n[2:]
        m = n.pop(0)
    if len(n) not in (1, 2):
        return None
    y = n[1] if len(n) == 2 else 0
    if 0 < y and y < 100:
        y += 2000
    if y and (y < 1900 or y > 2999) or not is_day(y or 2000, m, n[0]):
        return None
    return [y, m, n[0]]

def in_order(s):
    all = []
    for name, y, m, d, nr in s["all"]:
        n = until(y, m, d)
        all.append([n < 0, abs(n), nr, name])
    return sorted(all)

def show(s):
    if s["name"]:
        page = [title(s["name"]), text("When is it? Write it like 12/24 or Dec 24. With a year it is only once.")]
        if s["why"]:
            page.append(text(s["why"]))
        return page + [field("The day", "when"), button("Never mind", "no")]
    page = [title("Days until")]
    all = in_order(s)
    if all:
        over, n, _, name = all[0]
        page += [big("Over" if over else "Today" if n == 0 else str(n)), text(name)]
    else:
        page.append(text("Nothing is on the list"))
    for over, n, _, name in all[1:]:
        page.append(row(name, "over" if over else "today" if n == 0 else str(n)))
    if len(all) < 40:
        page.append(field("Add something, like Lena's birthday", "add"))
    else:
        page.append(text("There is room for 40"))
    if all:
        page.append(button("Take the first one away", "away " + str(all[0][2])))
        if all[-1][0] and not all[0][0]:
            page.append(button("Take away what is over", "over"))
    page.append(every(600))
    return page

def tap(s, id, said):
    if id == "add" and said.strip() and len(s["all"]) < 40:
        s["name"], s["why"] = said.strip()[:60], ""
    elif id == "no":
        s["name"] = ""
    elif id == "when" and s["name"]:
        day = day_of(said)
        if day:
            s["all"].append([s["name"]] + day + [s["next"]])
            s["next"] += 1
            s["name"] = ""
        else:
            s["why"] = "I do not know such a day."
    elif id == "over":
        s["all"] = [e for e in s["all"] if until(e[1], e[2], e[3]) >= 0]
    elif id.startswith("away "):
        s["all"] = [e for e in s["all"] if e[4] != int(id[5:])]

def time(s):
    pass
