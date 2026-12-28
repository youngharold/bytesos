# The book of computers

What BytesOS has learned about starting old computers. One entry for each maker or model, in [computers.json](computers.json), free for everybody to use and to add to.

There are many lists of BIOS keys on the web. They contradict each other, and none says on which computer something was really tried. This one does.

| Field | Meaning |
| --- | --- |
| `maker`, `model` | as the computer itself reports them; without a model the entry is a first guess for that maker |
| `menu` | keys for the start menu, in the order to try them |
| `setup` | keys for the BIOS settings, in the order to try them |
| `settings` | what BytesOS needs, and how this computer calls it |
| `seen` | how often it worked on a real computer, and with which BIOS version. `0` means: from a list, not tried yet |

An entry has nothing in it that belongs to one person: no serial number, no name, no address. BytesOS shows what it would add and asks before it sends anything, see [how it learns](../docs/learning.md).

**Today every entry is a first guess from public lists.** The first real computers will confirm or correct them.
