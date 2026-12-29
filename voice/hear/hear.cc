// SPDX-License-Identifier: MIT
// hear: sound in (16 kHz, one channel, 16 bit, from a pipe), text out, one line for everything said
// between two pauses. It runs on the device itself, keeps nothing and tells nobody: once the model is
// loaded, it takes away its own right to open files and connections.
#include <fcntl.h>
#include <linux/audit.h>
#include <linux/filter.h>
#include <linux/seccomp.h>
#include <sys/prctl.h>
#include <sys/resource.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <unistd.h>

#include <cerrno>
#include <csignal>
#include <cstdio>
#include <cstdlib>
#include <deque>

#include "words.h"

namespace {

constexpr size_t kPiece = 512;  // 32 ms, what the speech detector takes
constexpr double kSecond = 16000.0 / kPiece;

int signs = -1;
void sign(const std::string &s) {
    if (signs >= 0 && write(signs, (s + "\n").c_str(), s.size() + 1) < 0) signs = -1;
}

// Is that speech? First a look at how loud it is, which costs nothing. Only what is louder than the
// room is given to the small model (Silero VAD, MIT).
class Speech {
public:
    Speech(Ort::Env &env, const std::string &file, const Ort::SessionOptions &o) : model_(model(env, file, o)), state_(256), input_(64 + kPiece) {}

    float operator()(const float *x) {
        float e = 1e-9f;
        for (size_t i = 0; i < kPiece; i++) e += x[i] * x[i] / kPiece;
        const float loud = 10 * std::log10(e);
        room_ = loud < room_ ? loud : std::min(room_ + 0.03f, loud);  // follows a quieter room at once, a louder one by 1 dB a second
        busy_ = loud > std::max(room_ + 5, -65.f) ? 16 : std::max(0, busy_ - 1);
        std::copy(input_.end() - 64, input_.end(), input_.begin());
        std::copy(x, x + kPiece, input_.begin() + 64);
        if (!busy_) {
            if (!idle_) std::fill(state_.begin(), state_.end(), 0.f);
            idle_ = true;
            return 0;
        }
        idle_ = false, asked++;
        int64_t rate = 16000;
        std::vector<int64_t> none;
        Ort::Value in[] = {tensor(input_.data(), {1, int64_t(input_.size())}), tensor(state_.data(), {2, 1, 128}), Ort::Value::CreateTensor<int64_t>(memory(), &rate, 1, none.data(), 0)};
        const char *names[] = {"input", "state", "sr"}, *out[] = {"output", "stateN"};
        auto r = model_.Run(Ort::RunOptions{}, names, in, 3, out, 2);
        std::memcpy(state_.data(), r[1].GetTensorData<float>(), state_.size() * sizeof(float));
        return *r[0].GetTensorData<float>();
    }
    long asked = 0;

private:
    Ort::Session model_;
    std::vector<float> state_, input_;
    float room_ = -40;
    int busy_ = 0;
    bool idle_ = true;
};

// From here on: no file, no connection, no other program. For all threads. What is open stays usable:
// the sound, the text, the signs.
bool lock() {
    rlimit none{0, 0};
    setrlimit(RLIMIT_CORE, &none);
    prctl(PR_SET_DUMPABLE, 0);
    prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0);
    std::vector<sock_filter> f = {BPF_STMT(BPF_LD | BPF_W | BPF_ABS, offsetof(seccomp_data, arch)), BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, AUDIT_ARCH_AARCH64, 1, 0),
                                  BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_KILL_PROCESS), BPF_STMT(BPF_LD | BPF_W | BPF_ABS, offsetof(seccomp_data, nr))};
    for (unsigned n : {SYS_openat, SYS_openat2, SYS_open_by_handle_at, SYS_open_tree, SYS_truncate, SYS_mknodat, SYS_mkdirat, SYS_unlinkat, SYS_symlinkat, SYS_linkat, SYS_renameat, SYS_renameat2,
                       SYS_fchmodat, SYS_fchownat, SYS_mount, SYS_fsopen, SYS_umount2, SYS_pivot_root, SYS_chroot, SYS_swapon, SYS_socket, SYS_socketpair, SYS_connect, SYS_accept, SYS_accept4, SYS_sendto,
                       SYS_sendmsg, SYS_sendmmsg, SYS_mq_open, SYS_shmget, SYS_shmat, SYS_msgget, SYS_semget, SYS_execve, SYS_execveat, SYS_ptrace, SYS_process_vm_readv, SYS_process_vm_writev,
                       SYS_pidfd_getfd, SYS_memfd_create, SYS_io_uring_setup, SYS_bpf, SYS_perf_event_open, SYS_init_module, SYS_finit_module, SYS_kexec_load, SYS_reboot, SYS_userfaultfd}) {
        f.push_back(BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, n, 0, 1));
        f.push_back(BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ERRNO | EPERM));
    }
    f.push_back(BPF_STMT(BPF_RET | BPF_K, SECCOMP_RET_ALLOW));
    sock_fprog p{static_cast<unsigned short>(f.size()), f.data()};
    if (syscall(SYS_seccomp, SECCOMP_SET_MODE_FILTER, SECCOMP_FILTER_FLAG_TSYNC, &p)) return false;
    return open("/", O_RDONLY) < 0 && socket(AF_INET, SOCK_DGRAM, 0) < 0;  // tried, not only believed
}

bool fill(float *x) {
    int16_t s[kPiece];
    for (size_t have = 0; have < sizeof s;) {
        ssize_t n = read(0, reinterpret_cast<char *>(s) + have, sizeof s - have);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) {
            if (!have) return false;
            std::memset(reinterpret_cast<char *>(s) + have, 0, sizeof s - have);
            break;
        }
        have += size_t(n);
    }
    for (size_t i = 0; i < kPiece; i++) x[i] = float(s[i]) / 32768.f;
    return true;
}

double now(clockid_t c) {
    timespec t;
    clock_gettime(c, &t);
    return double(t.tv_sec) + double(t.tv_nsec) * 1e-9;
}

[[noreturn]] void usage() {
    std::fputs("hear [-m FOLDER] [-w FILE] [-t THREADS] [-p SECONDS] [-g SECONDS] [-s FD] [-1] [-v]\n"
               "  sound on standard input: 16 kHz, one channel, 16 bit, no header\n"
               "  -m  folder with the models (.)     -w  words that are likely here, one in a line\n"
               "  -p  a pause this long ends a line (0.7)\n"
               "  -g  give up after this long without words (never)\n"
               "  -1  one line, then end             -s  write ready, speech, thinking, rest to this descriptor\n"
               "  -t  threads (4)                    -v  say at the end what it cost\n",
               stderr);
    std::exit(2);
}

}  // namespace

int main(int argc, char **argv) try {
    std::string dir = ".", list;
    int threads = 4, c;
    double pause = 0.7, patience = 0;
    bool once = false, tell = false;
    while ((c = getopt(argc, argv, "m:w:t:p:g:s:1v")) != -1) switch (c) {
        case 'm': dir = optarg; break;
        case 'w': list = optarg; break;
        case 't': threads = std::atoi(optarg); break;
        case 'p': pause = std::atof(optarg); break;
        case 'g': patience = std::atof(optarg); break;
        case 's': signs = std::atoi(optarg); break;
        case '1': once = true; break;
        case 'v': tell = true; break;
        default: usage();
        }
    if (optind != argc || threads < 1 || threads > 16 || pause < 0.2 || pause > 5 || patience < 0) usage();
    std::signal(SIGPIPE, SIG_IGN);
    fcntl(0, F_SETPIPE_SZ, 1 << 20);  // room for half a minute of sound while it thinks

    Ort::Env env(ORT_LOGGING_LEVEL_ERROR, "hear");
    Ort::SessionOptions many, one;
    many.SetIntraOpNumThreads(threads), one.SetIntraOpNumThreads(1);
    for (auto *o : {&many, &one}) {
        o->SetInterOpNumThreads(1), o->DisableCpuMemArena(), o->DisableMemPattern();  // give memory back after each line
        o->AddConfigEntry("session.intra_op.allow_spinning", "0");                    // threads sleep instead of turning in circles
        o->AddConfigEntry("session.load_model_format", "ORT");
        o->AddConfigEntry("session.use_ort_model_bytes_directly", "1");
        o->AddConfigEntry("session.use_ort_model_bytes_for_initializers", "1");
    }
    double t0 = now(CLOCK_MONOTONIC);
    Speech speech(env, dir + "/speech.ort", one);
    Words words(env, dir, many);
    if (!list.empty()) words.expect(list);
    if (!lock()) std::fputs("hear: this kernel cannot take rights away (seccomp), going on without\n", stderr);
    double t1 = now(CLOCK_MONOTONIC), busy = 0, said = 0;

    const size_t before = size_t(0.4 * kSecond), end = size_t(pause * kSecond), rest = std::min(end, size_t(0.3 * kSecond)), most = size_t(20 * kSecond);
    std::deque<std::vector<float>> last;  // the moment before somebody starts, or the first sound is lost
    std::vector<float> line, piece(kPiece);
    std::vector<float> chance;  // for each piece of the line
    size_t yes = 0, quiet = 0;
    double silence = 0;
    long pieces = 0;
    bool talking = false, stop = false;
    int result = 0;
    std::string guess;
    size_t guessed = 0;  // how much of the line the guess is about
    auto think = [&](size_t keep) {
        if (guessed == keep) return;
        double a = now(CLOCK_MONOTONIC);
        guess = words({line.begin(), line.begin() + long(keep * kPiece)}), guessed = keep;
        busy += now(CLOCK_MONOTONIC) - a, said += double(keep) / kSecond;
    };
    auto write_line = [&](size_t keep) {
        sign("thinking");
        think(keep), guessed = 0;
        const std::string &s = guess;
        if (s.find_first_not_of(" .,?") != std::string::npos) {
            if (std::printf("%s\n", s.c_str()) < 0 || std::fflush(stdout)) stop = true;  // nobody reads it any more
            silence = 0;
            if (once) stop = true;
        }
    };
    while (!stop && fill(piece.data())) {
        if (!pieces++) sign("ready");  // not before the microphone gives something
        float p = speech(piece.data());
        if (!talking) {
            last.push_back(piece);
            if (last.size() > before) last.pop_front();
            yes = p > 0.5f ? yes + 1 : 0;
            if (yes >= 3) {
                talking = true, quiet = 0, yes = 0;
                for (auto &l : last) line.insert(line.end(), l.begin(), l.end());
                chance.assign(last.size(), 1.f), last.clear();
                sign("speech");
            } else if (patience && (silence += 1 / kSecond) >= patience) {
                result = 3;
                break;
            }
            continue;
        }
        line.insert(line.end(), piece.begin(), piece.end()), chance.push_back(p);
        quiet = p < 0.35f ? quiet + 1 : 0;
        // After a third of the pause it already works out what was said. Mostly nothing follows, and the text is there sooner.
        if (quiet == rest && chance.size() < size_t(8 * kSecond)) think(chance.size());
        if (quiet >= end) {
            write_line(chance.size() - end + rest);
            // The end of this pause is the run-up of the next line, if it goes on at once.
            const size_t have = line.size() / kPiece;
            for (size_t i = have - std::min(before - 1, end - rest); i < have; i++) last.emplace_back(line.begin() + long(i * kPiece), line.begin() + long((i + 1) * kPiece));
            line.clear(), chance.clear(), talking = false;
            if (!stop) sign("rest");
        } else if (chance.size() >= most) {  // somebody does not stop: cut where it was most quiet
            size_t cut = size_t(std::min_element(chance.begin() + long(most / 2), chance.end()) - chance.begin()) + 1;
            write_line(cut);
            line.erase(line.begin(), line.begin() + long(cut * kPiece)), chance.erase(chance.begin(), chance.begin() + long(cut));
            quiet = std::min(quiet, chance.size());
            if (!stop) sign("speech");
        }
    }
    if (talking && !stop && !chance.empty()) write_line(chance.size());
    // The sound ended before somebody could speak: that is a fault, not silence
    if (once && !stop && !result) result = double(pieces) / kSecond < (patience ? patience : 1) ? 1 : 3;
    sign("rest");
    if (tell) {
        rusage r;
        getrusage(RUSAGE_SELF, &r);
        std::fprintf(stderr, "ready after %.2f s, sound %.1f s, speech %.1f s, work for it %.2f s, processor %.2f s, asked the detector for %ld of %ld pieces, most memory %ld MB\n", t1 - t0,
                     double(pieces) / kSecond, said, busy, now(CLOCK_PROCESS_CPUTIME_ID), speech.asked, pieces, r.ru_maxrss / 1024);
    }
    std::fflush(stdout);
    _exit(result);
} catch (const std::exception &e) {
    std::fprintf(stderr, "hear: %s\n", e.what());
    return 1;
}
