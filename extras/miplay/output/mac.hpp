// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <mach/mach_time.h>

static const double usPerTick = [] {
    mach_timebase_info_data_t b{};
    mach_timebase_info(&b);
    return double(b.numer) / b.denom / 1000.;
}();
static us nowUs() { return us(mach_absolute_time() * usPerTick); }

static void check(OSStatus status) {
    if (status != noErr)
        throw std::runtime_error("Core Audio error " + std::to_string(status));
}

static AudioObjectPropertyAddress
property(AudioObjectPropertySelector selector,
         AudioObjectPropertyScope scope = kAudioObjectPropertyScopeGlobal) {
    return {selector, scope, kAudioObjectPropertyElementMain};
}

template <typename T> static T readValue(AudioObjectID device, AudioObjectPropertyAddress key) {
    T value{};
    UInt32 size = sizeof(value);
    check(AudioObjectGetPropertyData(device, &key, 0, nullptr, &size, &value));
    return value;
}

static std::string textOf(AudioDeviceID id, AudioObjectPropertySelector key) {
    auto ref = readValue<CFStringRef>(id, property(key));
    if (!ref)
        return {};
    char s[2048]{};
    bool ok = CFStringGetCString(ref, s, sizeof(s), kCFStringEncodingUTF8);
    CFRelease(ref);
    return ok ? s : "";
}
static std::string bus(AudioDeviceID d) {
    switch (readValue<UInt32>(d, property(kAudioDevicePropertyTransportType))) {
    case kAudioDeviceTransportTypeBuiltIn:
        return "builtin";
    case kAudioDeviceTransportTypeUSB:
        return "usb";
    case kAudioDeviceTransportTypeBluetooth:
    case kAudioDeviceTransportTypeBluetoothLE:
        return "bluetooth";
    case kAudioDeviceTransportTypeHDMI:
    case kAudioDeviceTransportTypeDisplayPort:
        return "hdmi";
    case kAudioDeviceTransportTypeVirtual:
    case kAudioDeviceTransportTypeAggregate:
    case kAudioDeviceTransportTypeAirPlay:
        return "";
    default:
        return "audio";
    }
}
static void listOutputs() {
    auto list = property(kAudioHardwarePropertyDevices);
    auto outputs = property(kAudioDevicePropertyStreams, kAudioDevicePropertyScopeOutput);
    UInt32 bytes = 0;
    check(AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &list, 0, nullptr, &bytes));
    std::vector<AudioDeviceID> devices(bytes / sizeof(AudioDeviceID));
    check(
        AudioObjectGetPropertyData(kAudioObjectSystemObject, &list, 0, nullptr, &bytes, devices.data()));
    for (auto d : devices) {
        try {
            auto type = bus(d);
            if (type.empty())
                continue;
            check(AudioObjectGetPropertyDataSize(d, &outputs, 0, nullptr, &bytes));
            if (bytes != sizeof(AudioStreamID))
                continue;
            if (!readValue<UInt32>(d, property(kAudioDevicePropertyDeviceIsAlive)))
                continue;
            announce(textOf(d, kAudioDevicePropertyDeviceUID), textOf(d, kAudioObjectPropertyName),
                     type);
        } catch (const std::exception &) {
            continue;
        }
    }
}

static OSStatus onListChange(AudioObjectID, UInt32, const AudioObjectPropertyAddress *, void *) {
    inventoryChanged = true;
    return noErr;
}
static void observeOutputs() {
    auto list = property(kAudioHardwarePropertyDevices);
    AudioObjectAddPropertyListener(kAudioObjectSystemObject, &list, onListChange, nullptr);
}
static void idleObserver() {
    if (CFRunLoopRunInMode(kCFRunLoopDefaultMode, .5, false) == kCFRunLoopRunFinished)
        std::this_thread::sleep_for(std::chrono::milliseconds(500));
}

struct Output {
    Render &r;
    std::atomic<int> underruns{0};
    std::atomic<bool> failed{false};
    AudioDeviceID device = kAudioObjectUnknown;
    AudioDeviceIOProcID proc = nullptr;
    unsigned channels = 0;
    int volume = -1, muted = -1;
    us latency = 0;
    static OSStatus output(AudioDeviceID, const AudioTimeStamp *, const AudioBufferList *,
                           const AudioTimeStamp *, AudioBufferList *data, const AudioTimeStamp *at,
                           void *ptr) {
        auto &s = *static_cast<Output *>(ptr);
        if ((at->mFlags & kAudioTimeStampHostTimeValid) && data->mNumberBuffers == 2 &&
            s.channels == 2 && data->mBuffers[0].mNumberChannels == 1 &&
            data->mBuffers[1].mNumberChannels == 1 && data->mBuffers[0].mData &&
            data->mBuffers[1].mData &&
            data->mBuffers[0].mDataByteSize == data->mBuffers[1].mDataByteSize) {
            s.r.fill(static_cast<float *>(data->mBuffers[0].mData),
                     data->mBuffers[0].mDataByteSize / sizeof(float), 1,
                     us(at->mHostTime * usPerTick) + s.latency,
                     static_cast<float *>(data->mBuffers[1].mData));
            return noErr;
        }
        if (!(at->mFlags & kAudioTimeStampHostTimeValid) || data->mNumberBuffers != 1 ||
            data->mBuffers[0].mNumberChannels != s.channels || !data->mBuffers[0].mData) {
            s.failed = true;
            return noErr;
        }
        auto &buf = data->mBuffers[0];
        s.r.fill(static_cast<float *>(buf.mData), buf.mDataByteSize / (sizeof(float) * s.channels),
                 s.channels, us(at->mHostTime * usPerTick) + s.latency);
        return noErr;
    }

    explicit Output(Render &renderer, const char *name, bool probe = false) : r(renderer) {
        auto list = property(kAudioHardwarePropertyDevices);
        auto outputs = property(kAudioDevicePropertyStreams, kAudioDevicePropertyScopeOutput);
        UInt32 bytes = 0;
        check(AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &list, 0, nullptr, &bytes));
        std::vector<AudioDeviceID> devices(bytes / sizeof(AudioDeviceID));
        check(AudioObjectGetPropertyData(kAudioObjectSystemObject, &list, 0, nullptr, &bytes,
                                         devices.data()));
        for (auto d : devices) {
            if (name && name[0] == '@' ? "@" + hexText(textOf(d, kAudioDevicePropertyDeviceUID)) != name
                                       : bus(d) != "builtin")
                continue;
            check(AudioObjectGetPropertyDataSize(d, &outputs, 0, nullptr, &bytes));
            if (!bytes)
                continue;
            if (device != kAudioObjectUnknown || bytes != sizeof(AudioStreamID))
                throw std::runtime_error("Ambiguous built-in output");
            device = d;
        }
        if (device == kAudioObjectUnknown)
            throw std::runtime_error("No built-in output");
        if (probe)
            return;
        auto stream = readValue<AudioStreamID>(device, outputs);
        auto fmt =
            readValue<AudioStreamBasicDescription>(stream, property(kAudioStreamPropertyVirtualFormat));
        if (fmt.mFormatID != kAudioFormatLinearPCM || !(fmt.mFormatFlags & kAudioFormatFlagIsFloat) ||
            fmt.mBitsPerChannel != 32 || fmt.mChannelsPerFrame < 1 || fmt.mSampleRate < 8000 ||
            ((fmt.mFormatFlags & kAudioFormatFlagIsNonInterleaved) && fmt.mChannelsPerFrame > 2))
            throw std::runtime_error("Unsupported Core Audio format");
        channels = fmt.mChannelsPerFrame;
        r.rate = fmt.mSampleRate;
        const auto scope = kAudioDevicePropertyScopeOutput;
        const auto latencyFrames =
            readValue<UInt32>(device, property(kAudioDevicePropertyLatency, scope)) +
            readValue<UInt32>(stream, property(kAudioStreamPropertyLatency));
        latency = us(std::llround(latencyFrames * 1e6 / r.rate));
        auto mute = property(kAudioDevicePropertyMute, scope);
        if (AudioObjectHasProperty(device, &mute))
            muted = readValue<UInt32>(device, mute) ? 1 : 0;
        auto vol = property(kAudioDevicePropertyVolumeScalar, scope);
        if (AudioObjectHasProperty(device, &vol))
            volume = int(std::lround(100 * readValue<Float32>(device, vol)));
        check(AudioDeviceCreateIOProcID(device, output, this, &proc));
        OSStatus status = AudioDeviceStart(device, proc);
        if (status != noErr) {
            AudioDeviceDestroyIOProcID(device, proc);
            check(status);
        }
    }
    ~Output() {
        if (!proc)
            return;
        AudioDeviceStop(device, proc);
        AudioDeviceDestroyIOProcID(device, proc);
    }
};
