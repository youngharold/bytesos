# Small programs that an AI writes for you

You say what you need: "a timer for tea", "how many glasses of water I drink", "a tip calculator". A model writes a small program for exactly that, the device tries it, and it is on your screen. There is no shop, no account and nothing to install.

**State, December 29, 2026:** it works on a real phone, the [Nexus 6P](../devices/angler.md), and on virtual old computers. A model of 35 billion parameters on a computer at home writes the programs. No real old computer has done it yet.

## Ten that are ready
Nobody has to wait for an AI to write a timer once more. Under **Programs**, **Take a ready one** has these from the beginning, on a phone and on an old computer, also where no AI can be reached:

| | |
| --- | --- |
| Calculator | large keys, four kinds of sums |
| Counter | glasses of water, push-ups: a count for each day, and the days before |
| Days until | birthdays, holidays, a trip: `12/24`, `Dec 24` or `24 December 2028` |
| Dice | one to six of them, or a coin |
| Kitchen units | cups, spoons, ounces, pounds and degrees, in both directions, also `1 1/2` |
| List | for shopping or things to do, with what is done below |
| Stopwatch | with rounds |
| Three in a row | against the device, which does not lose |
| Timer | from one minute to ninety-nine |
| Tip | what to give, and what each one pays |

The one that you take is yours. It runs in the same locked room as one that an AI has written, and an AI can change it for you. When you say on the phone, at **Ask**, what you need, and one of these does it, the model names that one first.

They are plain texts in [programs/ready](../programs/ready), each with its name in the first line and what somebody would have asked for in the second. **Yours can be there too:** put such a text into that folder and open a pull request. `go test ./ready` in `programs/` lets a wild user press everything 1500 times over some simulated years, and it must never stumble. Nothing that you have on your device goes anywhere by itself.

## Using it on a phone
Touch **Programs** on the first page, then **Make a new one**. Type what you need with the keys on the screen, or [say it](../start/README.md). The rest happens by itself:

1. The letter goes to the AI at home that also answers your questions, so there is nothing to agree to. The page says what is happening. You can put the phone away: it goes on, and when the program is ready the screen wakes and shows it. Our first one, "water glasses goal 8", was there after less than a minute.
2. When that one does not answer, or cannot do it, the phone says so. If you have [set up a company's model](plug.md#a-stronger-ai-with-your-own-key), you can ask that one. The page shows what would leave your home and to whom. **Read every word** shows all of it, and nothing goes out before you touch **Send it**.

The programs and what they remember are in one file on the phone's storage. What you have pressed is on the storage a few seconds later. A clock or a timer keeps the screen on for half an hour, as long as something on its page changes. After that, or when you leave it, it stands still.

The small model on the phone itself is not used for this: it is too small to write programs.

## Using it on a computer
At the start screen of a computer with BytesOS choose **Programs**, or press `P`.

1. **Make a new one.** Type what you need in your own words, on the keyboard or with the keys on the screen.
2. It takes a stronger model than the small one on an old computer. If you have not chosen one yet, it asks you which: one at home, or one of a company with [your own key](plug.md#a-stronger-ai-with-your-own-key).
3. You see your words and to whom they would go, and say yes. With them go only the rules below, which are the same for everybody. Type `all` instead to read every word first.
4. After a few minutes the program opens by itself. A large model on a computer at home took between two and a half and five for each of our first four. Esc stops it at any time.

The three dots at the top of a program let you **change it** ("add a button for half a glass"), let it begin anew, or take it away. The last two ask first. A changed program goes on with what the old one remembered, and when it cannot, you keep the old one. If a program makes a mistake, it says so in one sentence, and "Let the AI repair it" sends the program back with that mistake, after another yes.

Up to 30 programs stay on the disk when BytesOS is installed there, together with what they remember. A phone that does not own the computer can fill 20 of these places. Without an installation they are in the memory until the computer is switched off, and they come along when you install it before that.

## From the phone to a computer
While the phone is the [plug](plug.md) of a computer that runs BytesOS, touch the three dots at the top of a program and then **Send it to the computer**. It is in the list there a few seconds later, and somebody at that computer opens it. From home, `reach program FILE` does the same, also with a computer that has started from its own disk.

**Without a cable.** A computer that [got BytesOS from the phone](plug.md#copy-yourself) needs none. When you have one, the button is called **Send it to a computer**, and the page behind it shows each of yours and whether it answers in the network of the house. Touch the one that shall have it.

- **What it remembers stays on the phone.** Only its text goes along, and the wish that it was made from.
- **The computer believes nobody.** It uses the program about a hundred times in the locked room first, like one that an AI has just written, and takes it only if it works. It also goes over the name and all other words that came with it.
- **It does not list the programs that are there already.** One with the same name gets a number. One that is there word for word is not put there twice, and whoever sends it hears its name.
- It only goes this way. A computer does not send programs to the phone yet.

## What a program can do, and what not
It gets what somebody pressed, typed, and what time it is. It says what stands on its page. That is all:

- **no files, no network, no other program, nothing of the device.** Not because it is forbidden to it: the language has no words for these things.
- It is run in a locked room of its own as well: a process without rights, without files and without a socket, with little memory, and with a short list of what it may ask the kernel for. On a real phone we have put a program in there that had broken out of its language, and had it try to open files, use the network, start and stop other programs and get rights. It could do none of that.
- One that never ends or eats all memory is stopped, at the latest after ten seconds. It loses the step it was in, and what it remembered before that stays.
- **It costs nothing while you do not touch it.** A program is asleep between two steps. One with a clock is woken for each tick, and only as long as it is on the screen.

So it does not matter much how clever, how careless or how bad the model was that wrote it. A program can show something wrong, forget what you told it, or be slow, but it cannot reach anything else.

## What leaves your home
Nothing by itself, and never what a program remembers as a whole. Three letters are possible. Each needs a yes on a page that says what is in it, and `all` shows every word:

- **A new program:** your words and the rules.
- **A change:** your words, the program and the rules. If the new text cannot go on with what the old one remembers, the model only hears that it is so, and not why.
- **A repair:** the words you once made it with, the program, the rules and the mistake. An error message can hold something that you have typed. We keep the number of the line, and take out all other numbers, single letters and every word that is neither in the program nor in ordinary error messages. A small piece can still be left, so read the mistake before you say yes. It is on that page.

While a model works on a program, it gets its own mistakes back up to three times without a new question. They come from trying the program with made-up words, not from yours. The only exception is that one sentence about a change that does not fit.

## How it is made
The model gets one letter: what you need, and [the rules](../programs/rules.md). They fit on two pages, because the language is small: [Starlark](https://github.com/google/starlark-go), a little Python without imports, and ten words for what can stand on a page. A program has four functions:

```python
# Water
def start():
    return {"glasses": 0}

def show(s):
    return [title("Water"), big(s["glasses"]), button("One more", "more"), button("One less", "less")]

def tap(s, id, said):
    if id == "more":
        s["glasses"] += 1
    elif s["glasses"] > 0:
        s["glasses"] -= 1
```

The fourth is `time(s)`, for programs with `every(1)` on their page.

Then the computer does what no person would have the patience for. It uses the new program about a hundred times and presses everything that can be pressed, with sensible and with silly words typed into the fields. If something goes wrong, the model hears it as precisely as this: `when somebody presses "Go": line 47, in tap: list index: got float, want int`. It repairs the program, at most three times.

Our start screen draws the page. So every program looks like the rest of BytesOS and works with a finger, a mouse and a keyboard, on a small screen and on a large one, and the model never has to think about any of that.

## What it does not do yet
- A program is used at the screen of its own device. Home can send one, but not open or see it. What you do in it on the phone is not on the computer.
- They cannot look something up, ring, or know anything about your house. Each of these will be a word in the language that you allow for one program, or do not.
- One that an AI wrote for you cannot be shared from the device yet, only [by hand](#ten-that-are-ready). That is [step 12](roadmap.md), and it is why a program is a readable text with its wish beside it, and why the computer that runs it does not have to trust it.
- The page is in plain letters of the English keyboard.

## Trying it without an old computer
`programs/try` asks a model on your own computer and shows what it has written:

```
cd programs && go run ./try http://127.0.0.1:1234/v1 MODEL "a tip calculator" tips.star
```

`tools/setup-test.sh old make` rehearses all of it with a virtual computer and a pretended model that first answers with a wrong word, then with a program that eats all memory, then with one that never ends. `old given` rehearses the sending, with bad programs among the good ones, an installation and a power cut.
