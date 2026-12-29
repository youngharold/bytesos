# Google Nexus 6P (`angler`)

Made by Huawei. Snapdragon 810, 3 GB memory, screen 1440 x 2560. Tested on one phone with 64 GB.

The Bytes Kernel for it is in [kernel/nexus-6p](../kernel/nexus-6p/README.md). What follows is the system that does the daily work until then. Its kernel, all programs and the installation are in [Second Shift](https://github.com/youngharold/second-shift).

| | |
| --- | --- |
| Start from its own storage | works |
| Four small cores, speed, heat sensors, sleep | works |
| Four large cores | off on purpose: they use the most power and fail on many of these phones |
| Screen | works |
| Wi-Fi | works, with the software from the phone's own storage |
| Battery and charging | read, and held about half full while the phone stays on its cable |
| Comes back after a crash or a freeze | works, with three watchdogs |
| Touch | works, first tests |
| Graphics chip | the kernel starts it, nothing uses it yet. The start screen does not need it |
| Microphones | yes, all three. [One sentence as text](../docs/voice.md) runs on the phone |
| Loudspeakers, Bluetooth, cameras, calls | not tried |
| Keyboard and mouse on the cable | not built |
