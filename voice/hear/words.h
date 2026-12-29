// SPDX-License-Identifier: MIT
// The recognizer: a Zipformer transducer (SpeedASR-v1-65M, Apache 2.0) on ONNX Runtime (MIT).
#pragma once
#include <fcntl.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

#include <algorithm>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <map>
#include <memory>
#include <set>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

#include "onnxruntime_cxx_api.h"
#include "sound.h"

inline Ort::MemoryInfo &memory() {
    static Ort::MemoryInfo m = Ort::MemoryInfo::CreateCpu(OrtDeviceAllocator, OrtMemTypeCPU);
    return m;
}

template <class T> Ort::Value tensor(T *p, const std::vector<int64_t> &shape) {
    size_t n = 1;
    for (auto d : shape) n *= size_t(d);
    return Ort::Value::CreateTensor<T>(memory(), p, n, shape.data(), shape.size());
}

// The file itself serves as memory for the numbers of a model, so they are there only once.
inline Ort::Session model(Ort::Env &env, const std::string &file, const Ort::SessionOptions &o) {
    int f = open(file.c_str(), O_RDONLY | O_CLOEXEC);
    struct stat s;
    if (f < 0 || fstat(f, &s) || s.st_size == 0) throw std::runtime_error("cannot read " + file);
    void *p = mmap(nullptr, size_t(s.st_size), PROT_READ, MAP_PRIVATE, f, 0);
    close(f);
    if (p == MAP_FAILED) throw std::runtime_error("cannot map " + file);
    return Ort::Session(env, p, size_t(s.st_size), o);
}

class Words {
public:
    float push = 0.7f;  // how much a letter of an expected word helps
    int paths = 4;      // how many readings are followed at the same time

    Words(Ort::Env &env, const std::string &dir, const Ort::SessionOptions &o)
        : encoder_(model(env, dir + "/encoder.ort", o)), decoder_(model(env, dir + "/decoder.ort", o)), joiner_(model(env, dir + "/joiner.ort", o)) {
        std::ifstream f(dir + "/tokens.txt");
        std::string piece;
        for (size_t i; f >> piece >> i;) {
            if (piece_.size() <= i) piece_.resize(i + 1);
            piece_[i] = piece;
            if (piece == "<unk>") unknown_ = int64_t(i);
        }
        if (piece_.size() < 3) throw std::runtime_error("no tokens.txt in " + dir);
        for (size_t i = 0; i < encoder_.GetInputCount(); i++) names_.push_back(encoder_.GetInputNameAllocated(i, alloc_).get());
        context_ = size_t(decoder_.GetInputTypeInfo(0).GetTensorTypeAndShapeInfo().GetShape()[1]);
    }

    // Words that are likely here, one entry in a line: "Dell", or with what is often heard instead:
    // "BIOS: bias, buy us". They help where the sound leaves a choice, and decide how a word is written.
    void expect(const std::string &file) {
        std::ifstream f(file);
        if (!f) throw std::runtime_error("cannot read " + file);
        for (std::string line; std::getline(f, line);) {
            if (line.empty() || line[0] == '#') continue;
            const size_t colon = line.find(':');
            std::string shown = line.substr(0, colon);
            shown.erase(shown.find_last_not_of(" \t\r") + 1);
            std::string rest = colon == std::string::npos ? "" : line.substr(colon + 1);
            const auto own = split(shown);
            if (own.empty()) continue;
            for (auto &w : own) {
                if (w.size() < 3) continue;  // short ones are everywhere
                whole_.insert(w);
                for (size_t i = 1; i <= w.size(); i++) start_.insert(w.substr(0, i));
            }
            written_.push_back({own, shown});
            std::istringstream others(rest);
            for (std::string o; std::getline(others, o, ',');)
                if (auto w = split(o); !w.empty()) written_.push_back({w, shown});
        }
        std::stable_sort(written_.begin(), written_.end(), [](auto &i, auto &j) { return i.first.size() > j.first.size(); });
    }

    std::string operator()(std::vector<float> sound) {
        if (sound.size() < 16000) sound.resize(16000, 0.f);  // it was never taught less than a second
        std::vector<float> x = bands_(sound);
        int64_t rows = int64_t(x.size()) / Bands::kBands;
        Ort::Value in[] = {tensor(x.data(), {1, rows, Bands::kBands}), tensor(&rows, {1})};
        const char *names[] = {names_[0].c_str(), names_[1].c_str()}, *out[] = {"encoder_out", "encoder_out_lens"};
        auto e = encoder_.Run(Ort::RunOptions{}, names, in, 2, out, 2);
        return spell(pretty(search(e[0].GetTensorData<float>(), e[0].GetTensorTypeAndShapeInfo().GetShape())));
    }

private:
    Ort::AllocatorWithDefaultOptions alloc_;
    Ort::Session encoder_, decoder_, joiner_;
    std::vector<std::string> names_, piece_;
    std::set<std::string> start_, whole_;
    std::vector<std::pair<std::vector<std::string>, std::string>> written_;
    size_t context_;
    Bands bands_;

    static constexpr int64_t kSilent = 0;
    int64_t unknown_ = -1;

    struct Path {
        std::vector<int64_t> said;
        double score;      // from the model
        double kept;       // help for expected words that are complete
        std::string word;  // the word it is in the middle of
    };

    // The start of an expected word helps while it lasts, a complete one for good.
    double total(const Path &p) const { return p.score + p.kept + (start_.count(p.word) ? push * double(p.word.size()) : 0); }

    void end_word(Path &p) const {
        if (whole_.count(p.word)) p.kept += push * double(p.word.size());
        p.word.clear();
    }

    static bool begins(const std::string &p) { return p.compare(0, 3, "\xe2\x96\x81") == 0; }

    void add(Path &p, int64_t piece) const {
        const std::string &s = piece_[size_t(piece)];
        p.said.push_back(piece);
        if (s[0] == '<') return end_word(p);
        if (begins(s)) end_word(p), p.word = s.substr(3);
        else p.word += s;
    }

    // Every 40 ms each path either stays silent or adds one piece of a word. The best few go on.
    std::vector<int64_t> search(const float *e, const std::vector<int64_t> &shape) {
        const size_t frames = size_t(shape[1]), width = size_t(shape[2]), all = piece_.size();
        const size_t few = std::min(all, size_t(start_.empty() ? paths : 4 * paths));  // pieces looked at for each path
        std::map<std::vector<int64_t>, std::vector<float>> seen;                       // what the decoder said about the last pieces
        std::vector<Path> now{Path{std::vector<int64_t>(context_, -1), 0, 0, ""}};  // -1: nothing was said yet
        now[0].said.back() = kSilent;
        std::vector<float> a, b;
        std::vector<int64_t> order(all);
        for (size_t t = 0; t < frames; t++) {
            a.clear(), b.clear();
            for (auto &p : now) {
                std::vector<int64_t> last(p.said.end() - long(context_), p.said.end());
                auto &d = seen[last];
                if (d.empty()) d = decode(last);
                a.insert(a.end(), e + t * width, e + (t + 1) * width), b.insert(b.end(), d.begin(), d.end());
            }
            const int64_t n = int64_t(now.size());
            Ort::Value in[] = {tensor(a.data(), {n, int64_t(width)}), tensor(b.data(), {n, int64_t(b.size()) / n})};
            const char *names[] = {"encoder_out", "decoder_out"}, *out[] = {"logit"};
            auto r = joiner_.Run(Ort::RunOptions{}, names, in, 2, out, 1);
            const float *x = r[0].GetTensorData<float>();
            std::vector<Path> next;
            for (auto &p : now) {
                double sum = 0;
                const float top = *std::max_element(x, x + all);
                for (size_t i = 0; i < all; i++) sum += std::exp(x[i] - top), order[i] = int64_t(i);
                std::partial_sort(order.begin(), order.begin() + long(few), order.end(), [&](int64_t i, int64_t j) { return x[i] > x[j]; });
                for (size_t k = 0; k < few; k++) {
                    const int64_t piece = order[k];
                    Path q = p;
                    q.score += x[piece] - top - std::log(sum);
                    if (piece != kSilent && piece != unknown_) add(q, piece);
                    auto same = std::find_if(next.begin(), next.end(), [&](const Path &o) { return o.said == q.said; });
                    if (same == next.end()) {
                        next.push_back(std::move(q));
                    } else {  // two ways to the same words count together
                        const double hi = std::max(same->score, q.score), lo = std::min(same->score, q.score);
                        same->score = hi + std::log1p(std::exp(lo - hi));
                    }
                }
                x += all;
            }
            std::sort(next.begin(), next.end(), [this](const Path &i, const Path &j) { return total(i) > total(j); });
            if (next.size() > size_t(paths)) next.resize(size_t(paths));
            now = std::move(next);
        }
        for (auto &p : now) end_word(p);
        const Path &best = *std::max_element(now.begin(), now.end(), [this](const Path &i, const Path &j) { return total(i) < total(j); });
        return {best.said.begin() + long(context_), best.said.end()};
    }

    std::vector<float> decode(std::vector<int64_t> &last) {
        Ort::Value in = tensor(last.data(), {1, int64_t(context_)});
        const char *names[] = {"y"}, *out[] = {"decoder_out"};
        auto r = decoder_.Run(Ort::RunOptions{}, names, &in, 1, out, 1);
        const float *p = r[0].GetTensorData<float>();
        return {p, p + r[0].GetTensorTypeAndShapeInfo().GetElementCount()};
    }

    // Words in small letters; everything that is no letter, number or ' separates them.
    static std::vector<std::string> split(const std::string &s, std::vector<std::pair<size_t, size_t>> *place = nullptr) {
        std::vector<std::string> out;
        for (size_t i = 0; i < s.size();) {
            auto inside = [&](size_t k) { return k < s.size() && (std::isalnum(uint8_t(s[k])) || s[k] == '\''); };
            size_t from = i;
            std::string w;
            while (inside(i)) w += char(std::tolower(uint8_t(s[i++])));
            if (w.empty()) i++;
            else if (out.push_back(w); place) place->push_back({from, i});
        }
        return out;
    }

    // Writes the expected words as the list does.
    std::string spell(const std::string &s) const {
        if (written_.empty()) return s;
        std::vector<std::pair<size_t, size_t>> at;
        const auto w = split(s, &at);
        std::string out;
        size_t done = 0;
        for (size_t i = 0; i < w.size();) {
            auto hit = std::find_if(written_.begin(), written_.end(), [&](auto &e) { return e.first.size() <= w.size() - i && std::equal(e.first.begin(), e.first.end(), w.begin() + long(i)); });
            if (hit == written_.end()) { i++; continue; }
            out += s.substr(done, at[i].first - done), done = at[i + hit->first.size() - 1].second, i += hit->first.size();
            const bool first = out.find_last_not_of(' ') == std::string::npos || std::strchr(".?", out[out.find_last_not_of(' ')]);
            out += hit->second;
            if (first) out[out.size() - hit->second.size()] = char(std::toupper(uint8_t(hit->second[0])));
        }
        return out + s.substr(done);
    }

    // The model writes small letters and says behind a word how it looks: <cap>, <upp>, <.>
    std::string pretty(const std::vector<int64_t> &said) const {
        std::string s;
        size_t word = 0;
        bool space = false;
        for (auto t : said) {
            std::string p = piece_[size_t(t)];
            if (p == "<cap>" || p == "<upp>") {
                for (size_t i = word; i < s.size() && (p == "<upp>" || i == word); i++) s[i] = char(std::toupper(uint8_t(s[i])));
            } else if (p[0] == '<') {
                if (p.size() == 3) s += p[1];
            } else {
                if (begins(p)) space = true, p.erase(0, 3);
                if (p.empty()) continue;
                if (space) s += s.empty() ? "" : " ", word = s.size(), space = false;
                s += p;
            }
        }
        return s;
    }
};
