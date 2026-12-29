// SPDX-License-Identifier: MIT
// pace FILE...   writes recordings as slowly as a microphone would: 32 ms of sound every 32 ms
#include <fcntl.h>
#include <time.h>
#include <unistd.h>

int main(int argc, char **argv) {
    char b[1024];
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    for (int i = 1; i < argc; i++) {
        int f = open(argv[i], O_RDONLY);
        for (ssize_t n; f >= 0 && (n = read(f, b, sizeof b)) > 0;) {
            if (write(1, b, (size_t)n) < 0) return 1;
            if ((t.tv_nsec += 32000000) >= 1000000000) t.tv_nsec -= 1000000000, t.tv_sec++;
            clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, &t, 0);
        }
        if (f < 0) return 1;
        close(f);
    }
    return 0;
}
