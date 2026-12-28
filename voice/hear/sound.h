// SPDX-License-Identifier: MIT
// From sound to 80 numbers every 10 ms: how loud it is in 80 bands of pitch, as people hear them.
// The model was trained with these settings (those of Kaldi), so they must be the same here.
#pragma once
#include <cmath>
#include <complex>
#include <cstddef>
#include <vector>

class Bands {
public:
    static constexpr int kBands = 80, kStep = 160, kLength = 400, kSize = 512;

    Bands() : window_(kLength), turn_(kSize / 2) {
        for (int i = 0; i < kLength; i++) window_[size_t(i)] = float(std::pow(0.5 - 0.5 * std::cos(2 * M_PI * i / (kLength - 1)), 0.85));
        for (int i = 0; i < kSize / 2; i++) turn_[size_t(i)] = std::polar(1.f, float(-2 * M_PI * i / kSize));
        auto mel = [](double hz) { return 1127 * std::log(1 + hz / 700); };
        double low = mel(20), wide = (mel(8000 - 400) - low) / (kBands + 1);
        for (int b = 0; b < kBands; b++) {
            double from = low + b * wide, top = from + wide, to = top + wide;
            Band x{0, {}};
            for (int i = 0; i < kSize / 2; i++) {
                double m = mel(i * 16000.0 / kSize);
                if (m <= from || m >= to) continue;
                if (x.weight.empty()) x.first = i;
                x.weight.push_back(float(m <= top ? (m - from) / wide : (to - m) / wide));
            }
            band_.push_back(x);
        }
    }

    // Sound from -1 to 1. The ends are mirrored, so that n samples give n / 160 rows.
    std::vector<float> operator()(const std::vector<float> &x) const {
        const long n = long(x.size()), rows = (n + kStep / 2) / kStep;
        std::vector<float> out(size_t(rows) * kBands);
        std::vector<std::complex<float>> f(kSize);
        std::vector<float> w(kLength);
        for (long r = 0; r < rows; r++) {
            long at = r * kStep + kStep / 2 - kLength / 2;
            float mean = 0;
            for (long i = 0; i < kLength; i++) {
                long k = at + i;
                while (k < 0 || k >= n) k = k < 0 ? -k - 1 : 2 * n - 1 - k;
                mean += w[size_t(i)] = x[size_t(k)];
            }
            mean /= kLength;
            for (auto &v : w) v -= mean;
            for (size_t i = kLength - 1; i > 0; i--) w[i] -= 0.97f * w[i - 1];
            w[0] -= 0.97f * w[0];
            for (size_t i = 0; i < kSize; i++) f[i] = i < kLength ? w[i] * window_[i] : 0.f;
            fourier(f);
            for (int b = 0; b < kBands; b++) {
                float e = 0;
                const Band &y = band_[size_t(b)];
                for (size_t i = 0; i < y.weight.size(); i++) e += y.weight[i] * std::norm(f[size_t(y.first) + i]);
                out[size_t(r) * kBands + size_t(b)] = std::log(std::max(e, 1.1920929e-07f));
            }
        }
        return out;
    }

private:
    struct Band {
        int first;
        std::vector<float> weight;
    };
    std::vector<float> window_;
    std::vector<std::complex<float>> turn_;
    std::vector<Band> band_;

    void fourier(std::vector<std::complex<float>> &a) const {
        for (size_t i = 1, j = 0; i < kSize; i++) {
            size_t bit = kSize >> 1;
            for (; j & bit; bit >>= 1) j ^= bit;
            if (i < (j ^= bit)) std::swap(a[i], a[j]);
        }
        for (size_t len = 2; len <= kSize; len <<= 1)
            for (size_t i = 0; i < kSize; i += len)
                for (size_t k = 0; k < len / 2; k++) {
                    auto u = a[i + k], v = a[i + k + len / 2] * turn_[k * (kSize / len)];
                    a[i + k] = u + v, a[i + k + len / 2] = u - v;
                }
    }
};
