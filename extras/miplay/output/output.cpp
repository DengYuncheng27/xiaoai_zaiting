// SPDX-License-Identifier: AGPL-3.0-only
// Native device output. Standard input/output only; no network listener.
#include "render.hpp"
#include <chrono>
#include <iostream>
#include <stdexcept>
#include <string>
#include <thread>

using namespace lab;

// The local inventory uses a hex-encoded, platform-stable endpoint ID.
// Display names can contain arbitrary characters and need not be unique.
static std::string hexText(const std::string &s) {
    constexpr char digits[] = "0123456789abcdef";
    std::string result;
    for (unsigned char ch : s) {
        result.push_back(digits[ch >> 4]);
        result.push_back(digits[ch & 15]);
    }
    return result;
}

static void announce(const std::string &uid, const std::string &label, const std::string &transport) {
    if (!uid.empty() && !label.empty() && uid.size() <= 1024 && label.size() <= 1024)
        std::cout << '@' << hexText(uid) << '\t' << hexText(label) << '\t' << transport << '\n';
}

static std::atomic<bool> inventoryChanged{true};
#ifdef _WIN32
#include "windows.hpp"
#elif defined(__APPLE__)
#include "mac.hpp"
#else
#error "This probe supports macOS and Windows"
#endif

int main(int argc, char **argv) try {
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
#endif
    Render r;
    if (argc == 2 && std::string(argv[1]) == "--list") {
        listOutputs();
        return 0;
    }
    if (argc == 2 && std::string(argv[1]) == "--watch") {
        observeOutputs();
        auto due = std::chrono::steady_clock::now();
        while (std::cout.good()) {
            if (inventoryChanged.exchange(false) || std::chrono::steady_clock::now() >= due) {
                listOutputs();
                std::cout << "." << std::endl;
                due = std::chrono::steady_clock::now() + std::chrono::seconds(30);
            }
            idleObserver();
        }
        return 0;
    }
    if (argc == 3 && std::string(argv[2]) == "--probe") {
        Output probe(r, argv[1], true);
        return 0;
    }
    std::ios::sync_with_stdio(false);
    std::cout << "{\"boot\":true}" << std::endl;
    int frames = 0;
    float gain;
    std::string cmd;
    if (!(std::cin >> cmd))
        throw std::runtime_error("Missing audio header");
    const bool prepared = cmd == "prepare";
    if (!prepared && (cmd != "pcm" || !(std::cin >> frames) || frames < 1 || frames > sourceRate * 90))
        throw std::runtime_error("Invalid frame count");
    if (!(std::cin >> gain) || !(gain >= 0 && gain <= 1) || std::cin.get() != '\n')
        throw std::runtime_error("Invalid audio header");
    r.gain = gain;
    if (prepared) {
        // The sender's AAC-LC encoder adds 1024 samples of priming in ADTS.
        // Match that delay on the MP3 decoders without re-encoding.
        r.pcm.resize(1024 * 2);
        while (true) {
            uint32_t bytes;
            if (!std::cin.read(reinterpret_cast<char *>(&bytes), sizeof(bytes)) || bytes > 65536 ||
                bytes % 4 || r.pcm.size() + bytes / 2 > sourceRate * 2 * 1800)
                throw std::runtime_error("Invalid PCM block");
            if (!bytes)
                break;
            size_t start = r.pcm.size();
            r.pcm.resize(start + bytes / 2);
            if (!std::cin.read(reinterpret_cast<char *>(r.pcm.data() + start), bytes))
                throw std::runtime_error("Incomplete block");
        }
        if (r.pcm.size() <= 2048)
            throw std::runtime_error("Empty clip");
    } else {
        r.pcm.resize(size_t(frames) * 2);
        if (!std::cin.read(reinterpret_cast<char *>(r.pcm.data()), frames * 4))
            throw std::runtime_error("Incomplete PCM");
    }
    Output out(r, argc > 1 ? argv[1] : nullptr);
    for (int i = 0; i < 500 && !out.failed && r.buffers < 12; i++)
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    if (out.failed || r.buffers < 12)
        throw std::runtime_error("Audio clock did not advance");
    const int warmup = r.gaps.load();
    std::cout << "{\"ready\":true,\"frames\":" << r.pcm.size() / 2 << ",\"rate\":" << r.rate
              << ",\"volume\":" << out.volume << ",\"muted\":" << out.muted
              << ",\"latencyUs\":" << out.latency << "}" << std::endl;
    while (std::cin >> cmd) {
        if (out.failed || r.expired)
            throw std::runtime_error("Device disconnected or playback expired");
        if (cmd == "ping") {
            const auto t = nowUs();
            std::cout << "{\"time\":" << t << "}" << std::endl;
        } else if (cmd == "sync" && prepared) {
            us t;
            if (!(std::cin >> t >> gain) || t == 0 || t > nowUs() + 5000000 ||
                t < nowUs() - 1810000000 || !(gain >= 0 && gain <= 1))
                throw std::runtime_error("Invalid sync");
            r.gain = gain;
            r.deadline = nowUs() + 5000000;
            r.epoch = t;
            std::cout << "{\"armed\":true,\"error\":" << r.lastError << ",\"jumps\":" << r.corrections
                      << ",\"xruns\":" << out.underruns << "}" << std::endl;
        } else if (cmd == "anchor" && !prepared) {
            us t;
            if (!(std::cin >> t) || t < 1 ||
                (!r.epoch && (t - nowUs() < 100000 || t - nowUs() > 5000000)) ||
                (r.epoch && std::abs(t - r.epoch.load()) > 100000))
                throw std::runtime_error("Invalid or late playback timestamp");
            r.deadline = nowUs() + 7000000;
            r.epoch = t;
            std::cout << "{\"armed\":true}" << std::endl;
        } else if (cmd == "stats") {
            std::cout << "{\"time\":" << nowUs() << ",\"head\":" << r.head
                      << ",\"error\":" << r.lastError << ",\"peak\":" << r.peakError
                      << ",\"buffers\":" << r.buffers << ",\"signals\":" << r.signals
                      << ",\"first\":" << r.firstSignal << ",\"gaps\":" << r.gaps - warmup
                      << ",\"xruns\":" << out.underruns << ",\"jumps\":" << r.corrections << "}"
                      << std::endl;
        } else if (cmd == "stop")
            break;
        else
            throw std::runtime_error("Invalid command");
    }
    return 0;
} catch (const std::exception &e) {
    std::cerr << e.what() << std::endl;
    return 1;
}
