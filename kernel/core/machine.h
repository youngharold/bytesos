// SPDX-License-Identifier: GPL-2.0-only
// What run.c needs from a machine, and what it offers.
#pragma once
#include "program.h"
#include "frame.h"      // of the machine: struct frame, with the 12 registers of the program in r[]

#ifndef PROGRAMS                        // a machine that may have a network card has two more, see its build.sh
#define PROGRAMS 3
#endif
#define PACKETS  16                     // that wait for a program, or for the card
#define BOX      8                      // messages that wait for a program
#ifndef PIECE
#define PIECE    10000                  // microseconds until the next one gets its turn
#endif
#define HEAD     20                     // letters that the beginning of a line counts for
#define CODE_ROOM 0x40000

struct message { u32 what, x, y, rest[5]; };
enum { TOUCHED = 1, MOVED, LET_GO, FROM_PROGRAM = 16 };         // what. From program 1 it is 17: the kernel writes that

struct given { struct right right; u32 x, y; };                 // x, y: where a window is

enum state { NOTHING, READY, RESTING, WAITING, OVER, FALLEN };   // FALLEN: it will be started again
struct program {
        struct frame frame;             // its registers while it does not run
        enum state state;
        struct right rights[MOST_RIGHTS];
        u32 x[MOST_RIGHTS], y[MOST_RIGHTS], count;
        u64 until, used;                // microseconds
        u32 waits, place;               // waits: with which right. place: for what comes, in its memory
        u32 asked, code, wrong_at, stopped;             // stopped: it did not come to its end by itself
        struct message box[BOX];
        u32 put, taken;
};

// offered by run.c
const char *load(u32 n, const void *file, u32 bytes, const struct given *, u32 count);
struct program *program(u32 n);
int send(u32 n, const struct message *, u32 room);
void finger_at(int down, u32 x, u32 y);         // the program whose window is there hears of it
u64 turn(void);
void end(u32 n);                                // it is gone, and what it had is free

// offered by card.c. The machine finds the card and its three groups of registers: those that
// every card has, its own, and those that call it
struct card { volatile u8 *part[3]; u32 length[3], step; void (*may_reach)(int yes); };         // may_reach: the memory
void card_found(const struct card *);
void card_called(void);                         // its signal came
int card_there(void);
const char *card_on(u32 n);
void card_off(u32 n);
int card_calls(const struct program *);
u64 card_hand_over(struct program *, u32 n);
const char *card_answer(struct program *, u32 n, u32 word);
u32 card_carried(void);                         // packets that came since its driver began
u32 card_lost(void);                            // for which there was no room, since the start

void words(u32 n, const char *, u32 length);
void gone(u32 n, const char *why, u32 step);    // why = 0: it came to its end

void programs_start(u32 x, u32 y);              // first.c: x, y = where the button is
void programs_net(void);                        // the driver of the card and who speaks through it, if there is a card
void programs_speed(void);
void programs_harm(void);
void programs_walls(void);
void programs_report(void);
void start_again(u32 n);                        // a program that has fallen
#ifdef KILL
int killed(u32 n);                              // for tests: it is ended here, instead of getting its answer
#else
#define killed(n) 0
#endif

// wanted from the machine
void print(const char *);
void hex(u64);
void decimal(long);                             // words.c
void *memcpy(void *, const void *, u64);
void line(void);
enum why { ASKED, ENDED, REACHED, INTERRUPTED };
u8 *room_memory(u32 n);                         // where the kernel sees what the program has
void *room_code(u32 n);
u32 *room_places(u32 n);
void code_changed(u32 n);
void raw_code(u32 n, const u8 *, u32 bytes);    // for tests: instead of its first steps
void frame_new(u32 n, struct frame *);
u32 frame_step(u32 n, const struct frame *);    // at which step it stopped
u32 asked(const struct frame *);                // right and question
enum why enter(u32 n, struct frame *, u64 end); // the program runs until something happens
u64 now_us(void);
void window_fill(int x, int y, int w, int h, u32 color);
void window_show(void);
