// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include <algorithm>
#include <atomic>
#include <cmath>
#include <cstdint>
#include <vector>

namespace lab {
using us = int64_t;
constexpr int sourceRate = 48000;

// One writer (audio callback). The control thread updates the DAC time
// of source frame 0, expressed in this output's monotonic clock.
struct Render {
    std::vector<int16_t> pcm;
    double rate = 0;
    std::atomic<float> gain{0};
    std::atomic<us> epoch{0}, head{0}, peakError{0}, lastError{0};
    std::atomic<int> buffers{0}, signals{0}, gaps{0}, corrections{0};
    std::atomic<us> firstSignal{0}, deadline{0};
    std::atomic<bool> expired{false};
    double next = 0;
    bool running = false;
    us previousEnd = 0;

    // Timestamp of the first frame presented to the hardware. Feedback
    // corrects clock drift smoothly instead of periodically seeking.
    void fill(float *out, unsigned frames, unsigned channels, us time, float *right = nullptr) {
        const us origin = epoch.load();
        const double usPerFrame = 1e6 / rate;
        const double step = sourceRate / rate;
        const auto end = time + us(std::llround(frames * usPerFrame));
        if (previousEnd && std::abs(previousEnd - time) > 5000)
            ++gaps;
        previousEnd = end;
        head = end;
        ++buffers;
        std::fill_n(out, frames * channels, 0.f);
        if (right)
            std::fill_n(right, frames, 0.f);
        if (!origin || end <= origin)
            return;
        // A stalled controller must not leave a buffered clip playing on
        // its own. Only a fresh process can resume after losing the lease.
        if (expired.load() || time > deadline.load()) {
            expired = true;
            return;
        }
        const double expected = double(time - origin) * sourceRate / 1e6;
        if (!running) {
            next = expected;
            running = true;
        }
        double delta = expected - next;
        const us error = us(std::llround(delta * 1e6 / sourceRate));
        lastError = error;
        peakError = std::max(peakError.load(), std::abs(error));
        if (std::abs(error) > 15000) {
            // A discontinuity larger than 15ms cannot be hidden by gradual
            // resampling. Re-anchor and mark the test as discontinuous.
            next = expected;
            delta = 0;
            ++corrections;
        }
        const double increment = step * (1. + std::clamp(delta / (sourceRate * .32), -.004, .004));
        const int n = int(pcm.size() / 2);
        const auto volume = gain.load() / 32768.f;
        int audible = 0;
        for (unsigned i = 0; i < frames; i++, next += increment) {
            if (next < 0 || next >= n - 1)
                continue;
            int k = int(next) * 2;
            float mix = float(next - int(next));
            auto at = [&](int j) { return (pcm[j] + (pcm[j + 2] - pcm[j]) * mix) * volume; };
            float l = at(k), r = at(k + 1);
            if (right) {
                out[i] = l;
                right[i] = r;
            } else if (channels == 1)
                out[i] = (l + r) * .5f;
            else {
                out[i * channels] = l;
                out[i * channels + 1] = r;
            }
            if (std::max(std::abs(l), std::abs(r)) > .0005f) {
                if (!firstSignal.load())
                    firstSignal = time + us(std::llround(i * usPerFrame));
                ++audible;
            }
        }
        signals += audible;
    }
};
} // namespace lab
