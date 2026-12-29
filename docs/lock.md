# A lock for the device
A phone that lies in the kitchen is in everybody's hands. With a number, only those who know it can do something there.

## Set it up
**This device**, then **Lock**, then **Set a number**: at least four digits, twice the same. From then on the device is locked whenever its screen rests, and after each start. A display of another computer never rests while something moves there, so it is locked ten minutes after the last touch. Or say "lock yourself" at **Ask**.

The same page changes the number or takes it away. Both ask for the old one first.

## What can still be seen and done
| Without the number | |
| --- | --- |
| The clock, and whether all is well | yes, in one line |
| A server that [stays on the screen](https://github.com/youngharold/second-shift/blob/main/docs/server.md) | yes, while the screen rests |
| The [display of another computer](display.md) that stays on | the picture yes, but a finger does nothing there. A touch asks for the number, after one that lights the screen |
| Switching off, or starting again | yes, with the button at the side, except while it is a start drive for a computer |
| Everything else | no |

What the device does for you goes on while it is locked: it watches, it is a start drive for a computer, and an AI goes on writing your program. A timer stands still, like whenever its page is closed. If home asks something that needs a yes, the question waits behind the number.

## Wrong numbers
Four may be wrong. After that nobody can try for half a minute, then for one, two, four, and at last five minutes each time. This is written down before a number is checked, so switching the device off is no way around it. The right number makes the count begin anew.

## What it does not do
It keeps children and guests out, and nobody who comes with a cable, a computer and some time. The storage of the phone is not encrypted, and the cable leads to a command line. So take no number that opens something else, like your bank card: somebody who can read the storage can try all numbers of four digits in minutes.

## Forgotten
Then the cable helps, from the computer that the phone was set up with, in the folder of [Second Shift](https://github.com/youngharold/second-shift):

```sh
tools/phone-shell.py "rm /data/settings/lock.json; killall start"
```

The start screen begins anew and asks for nothing. If the file of the lock is damaged, no number is right, and this is the way as well.
