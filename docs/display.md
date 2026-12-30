# The screen of another computer
A phone with BytesOS can show the screen of another computer. Look at it, work there with a finger, or leave the phone beside your keyboard as one more display.

**State, December 29, 2026:** it works on a real phone, with virtual computers: the pictures, clicks, keys, and staying on. It has not been tried with a Mac or with the desktop of a real Linux computer yet.

## How it works
It speaks RFB, the language of VNC, because nearly everything has it already: the screen sharing of a Mac, desktops with Linux, and virtual computers in QEMU, Proxmox or Unraid. Nothing of BytesOS has to run there. The program is in [`view/`](../view/), about 1300 lines without other libraries. It trusts nothing that the other side sends: whatever comes, there is a picture or an error.

There is a connection only while the picture is on the screen. When the phone rests or shows another page, the other computer does no work for it.

## Set it up
On the phone, touch **Screens**. Computers that tell their network that they can be seen are in the list already, with **Add** beside them: a Mac does that, and many Linux desktops. For any other one touch **Add a computer**. It needs the address, and the password if there is one. Or say "add my computer in the office" at **Ask**.

They can also stand in the settings, `start.json`, for a phone that is set up from outside:

```json
"screens": [
  { "name": "Desk", "address": "192.168.1.30", "password": "…" },
  { "name": "Mac", "address": "192.168.1.31", "user": "anna", "password": "…" },
  { "name": "Second display", "address": "192.168.1.30:5901", "password": "…", "size": "1280x720" }
]
```

Without a port it is 5900. `user`, on the page **User**, is for computers that want a name as well. `size` asks for a picture of that size, which only does something where the screen is made for this phone alone. 1280x720 is good for a small screen: each point becomes exactly four on a phone with 2560x1440, so letters stay sharp.

On the other computer:

- **A Mac:** switch on Screen Sharing in its settings, under General, Sharing.
- **A virtual computer in QEMU:** `-vnc 0.0.0.0:1,password-secret=…` is port 5901. Proxmox and Unraid have a VNC port for each of theirs.
- **One more display for a desktop with Linux.** With Hyprland, make a screen that only the phone shows, and give it away with [wayvnc](https://github.com/any1/wayvnc):

  ```sh
  hyprctl output create headless phone
  hyprctl keyword monitor phone,1280x720@30,auto,1
  wayvnc -o phone 0.0.0.0
  ```

  Then move a window there, like to any other display. Give wayvnc a password and a certificate first, as its own page describes.

## With a finger
| Do this | It is |
| --- | --- |
| tap | a click. Two quick ones are a double click |
| hold until a ring appears, and let go | a click with the other button |
| hold until the ring appears, then move | it pulls along what is there |
| move | the wheel, or it moves the picture when that is larger than the screen |
| touch with two fingers | the buttons at the top come and go |

**Keys** are at the top, with Esc, Tab, Ctrl, Alt, the Windows key and the arrows. Ctrl, Alt and the Windows key wait for the next key. **Larger** doubles the picture at the place that you have touched last.

## As a display that stays
**Keep it on** makes the phone a display of that computer. It comes back after a restart of the phone. When nothing has moved there for ten minutes, the phone rests, and it wakes when something moves again. A clock or a blinking mark does not count as moving, and a few letters wake it only when more follow. When you put it to rest yourself, with the button at the side, it stays dark until you wake it. The picture shifts by a point or two over the minutes, so that nothing burns in.

You can also say it: "be a display of the desk" offers a button for it.

## Who can look
Everybody who can read what goes through your network could read an ordinary VNC picture, and what you type. So:

- **It encrypts when the other side can**, with TLS (VeNCrypt with a certificate). The first time it notes the certificate. When another one answers later, or the encryption is gone, it sends no password, says so and waits for you. The list of screens says which ones are encrypted.
- **Without that, use it only at home**, never over the internet. The password of old VNC has eight letters at most.
- The passwords are in files on the phone that only its own system can read. Each goes to its own computer and nowhere else.

## How fast
Measured on a Nexus 6P over Wi-Fi, with a picture of 1280x720 made larger to 2560x1440:

| What moves | Pictures in a second | Power |
| --- | --- | --- |
| nothing, a dark picture | | 1.0 W |
| single letters, on a bright page | as fast as they come | 4.0 W |
| a whole page of small text that scrolls | about 20 | 4.4 W |
| a film of 640x360 in it | about 5 | 3.1 W |

So it is good for a chat, a log, a dashboard, music, a page to read, and not for films. Most of the power is light: this screen makes its own, and black costs nothing. A dark desktop needs a quarter of a bright one. For comparison, the start page needs 0.8 W.

## What is missing
- No sound, and texts are not copied from one side to the other.
- The keys are those of an American keyboard.
- It finds only computers that announce themselves (multicast DNS, `_rfb._tcp`), and only while the list is on the screen. For others somebody has to know the address.
- Anybody in the same network can announce a computer with any name. So look at the address before you write a password there. One with a cable and a radio is in the list twice, because nobody can tell that from two.
- Whoever has the phone in the hand can open the screens in its list. [A number](lock.md) keeps them out.
- A computer that runs BytesOS shows its own screen [over the cable](plug.md#when-its-own-screen-is-broken) of the phone that started it, and not over the network yet.
