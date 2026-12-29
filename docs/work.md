# An old computer that works for you

A computer that runs BytesOS from its own disk can take over jobs: a program that your home sends, locked in, that answers only to your home. The first job we care about is a small AI model.

```sh
out/reach -on latitude ai small.gguf              # a small AI model works there
out/reach -on latitude open ai 127.0.0.1:8091     # speak to it from this machine, in a browser
                                                  # at http://ai.localhost:8091
out/reach -on latitude work                       # what runs there
out/reach -on latitude work ai                    # how it is, and what it wrote last
out/reach -on latitude end ai
```

`ai` looks at the processor and the memory of that very computer first, and takes the program and the limits that fit. [llama.cpp](https://github.com/ggml-org/llama.cpp) does the work, built by `tools/build-llama-pc.sh` in two versions: for processors from about 2009 on (SSE4.2), and from about 2013 on (AVX2). Older ones can do other jobs, but no AI yet.

Any other job is a small file, sent with `work NAME JOB.json`. Paths are seen from where that file lies:

```json
{
  "files": {"llama-server": "../out/llama-pc-v2", "model.gguf": "../models/small.gguf"},
  "run": ["llama-server", "-m", "/job/model.gguf", "--host", "/talk/door.sock"],
  "memory_mb": 900,
  "percent": 80,
  "again": true,
  "keep": true
}
```

`percent` is the part of all processors together that it may use, `again` starts it once more when it ends, and `keep` puts it on the computer's own disk, so that it goes on after a restart. `ai` does both.

## What happens
1. **Parts travel once.** Every file is known by its SHA-256 sum. What the computer has already is not sent again, what arrives damaged is thrown away, and what no job has used for an hour makes room.
2. **It is locked in** before its first instruction.
3. **Home speaks to it through one socket** in its folder, `/talk/door.sock`. The way there is the [same door](plug.md) as for everything else: one key, nothing else is open on the network.

Everything runs from memory. A job with `keep` also lies on the disk from which the computer starts, behind the two places for systems: first a list, then the files as plain bytes, without a file system. The list is written last and in turns into two places, so a power cut leaves the old jobs or the new ones. After a start every file is read once and must have its sum, or the job does not begin. The disk is open only while a file or the list is written and read back. That happens when home keeps a job or takes one off, at a start that has jobs on the disk, five minutes after these jobs began, and at each restart that somebody asks for. A computer that keeps no job never opens it for them. Home sees what is wrong in `work`.

The list also says whose jobs these are. When a computer gets a new home, the ones from before count for nothing, and until it has started again neither home can put anything on that disk over the network.

A job could be the reason why a computer stops. So after two starts in a row that did not last until five minutes after the jobs had begun, they wait for one start. They also wait when the phone or a stick started the computer, because then somebody is repairing something. A job that you send again without `keep` is taken off the disk.

`end` stops a job first and takes it off the disk then. If the disk does not let itself be written, the job has ended all the same, and home hears that it will come back after a restart.

## The room of a program
A program that home sends may be broken, or written in a hurry by a small model. So it is treated like a stranger. Four walls stand behind each other, and all of them are built into the kernel:

| Wall | What it does |
| --- | --- |
| What it sees | A world of its own with its files, which it cannot change, a small `/tmp`, and four harmless devices. No disk, no other program, no network. About the machine it learns little: the kernel's version, how many processors and how much memory there are |
| What it may use | Memory, processors and the number of children have a limit. Whoever wants more memory than its limit is ended. Memory is promised only once, so the others keep theirs |
| What it may ask | A list of about 160 questions to the kernel, for files, memory, time and threads. Everything else is refused: mounting, new worlds, other programs, modules, the network, the clock |
| What it is | A user without any right, and it cannot get one. It can start only what home has sent, no file that it has written itself |

`tools/work-test.sh` installs BytesOS on a virtual computer and sends it one good program and several bad ones. They try to get out in every way we know, eat all of the memory, have thousands of children, never rest, fill the folder that both sides see, or put a link where their socket should be. `tools/keep-test.sh` cuts the power and looks whether the right jobs come back, `tools/owner-test.sh` gives the computer to somebody else while the home before tries to leave something there. `tools/model-test.sh` lets a virtual computer with a processor of 2008 run a real model and asks it a question.

What these walls do not stop: a mistake in the kernel itself, and programs that guess something from how long things take. That is why home sends only programs it wants, and why the disks stay locked in the kernel as well.
