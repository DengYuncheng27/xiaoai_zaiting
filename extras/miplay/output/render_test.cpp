// SPDX-License-Identifier: AGPL-3.0-only
// Deterministic simulation. This test never opens an audio endpoint.
#include "render.hpp"
#include <cassert>
#include <iostream>

using namespace lab;

static void drift(double rate, double ppm) {
    Render r;
    r.rate = rate;
    r.gain = 1;
    us epoch = 1000000;
    r.epoch = epoch;
    r.pcm.resize(2 * sourceRate);
    const double actual = rate * (1 + ppm / 1e6);
    const int frames = 480;
    float out[frames * 2]{};
    // Simulate 10 minutes of a mismatched sound card. Silence past
    // the clip still advances the renderer, as in the real callback.
    for (int64_t first = 0; first < actual * 600; first += frames) {
        const us t = epoch + us(std::llround(first * 1e6 / actual));
        r.deadline = t + 7000000;
        r.fill(out, frames, 2, t);
    }
    double finalUs = std::abs(r.next * 1e6 / sourceRate - (r.head - epoch));
    assert(finalUs < 150 && r.peakError < 150 && !r.corrections && !r.gaps);
    std::cout << "600s rate=" << rate << " ppm=" << ppm << " max phase (us)=" << r.peakError
              << " final (us)=" << finalUs << "\n";
}

int main() {
    for (auto rate : {44100, 48000, 96000})
        for (auto ppm : {-200, 200})
            drift(rate, ppm);

    Render r;
    r.rate = 48000;
    r.gain = .5f;
    r.pcm.assign(48000 * 2, 16000);
    r.epoch = 1000000;
    r.deadline = 1051000;
    float out[480 * 2]{};
    r.fill(out, 480, 2, 995000);
    assert(r.signals == 240 && r.firstSignal == 1000000);
    assert(out[0] == 0 && out[479] == 0 && out[480] > .24f && out[480] < .25f);
    r.fill(out, 480, 2, 1040000);
    assert(r.corrections == 1 && r.gaps == 1);
    r.fill(out, 480, 2, 1060000);
    assert(r.expired && std::all_of(out, out + 960, [](float x) { return x == 0; }));
    r.deadline = 3000000;
    r.fill(out, 480, 2, 1070000);
    assert(r.expired && out[0] == 0);
    std::cout << "OK: sample boundary, gain, discontinuity, expired playback\n";
}
