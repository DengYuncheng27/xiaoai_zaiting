// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#define NOMINMAX
#define INITGUID
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <endpointvolume.h>
#include <functiondiscoverykeys_devpkey.h>
#include <devicetopology.h>
#include <fcntl.h>
#include <io.h>

static us nowUs() {
    static const double scale = [] {
        LARGE_INTEGER f;
        QueryPerformanceFrequency(&f);
        return 1e6 / f.QuadPart;
    }();
    LARGE_INTEGER ticks;
    QueryPerformanceCounter(&ticks);
    return us(ticks.QuadPart * scale);
}

static void check(HRESULT hr) {
    if (FAILED(hr))
        throw std::runtime_error("WASAPI error " + std::to_string(uint32_t(hr)));
}
template <class T> struct Com {
    T *ptr = nullptr;
    ~Com() {
        if (ptr)
            ptr->Release();
    }
    T *operator->() { return ptr; }
};

static std::string utf8(const wchar_t *value) {
    char s[2048]{};
    if (!value || !WideCharToMultiByte(CP_UTF8, 0, value, -1, s, sizeof(s), nullptr, nullptr))
        return {};
    return s;
}

static std::string propertyText(IMMDevice *d, const PROPERTYKEY &key) {
    Com<IPropertyStore> p;
    PROPVARIANT v{};
    if (FAILED(d->OpenPropertyStore(STGM_READ, &p.ptr)) || FAILED(p->GetValue(key, &v)))
        return {};
    auto s = v.vt == VT_LPWSTR ? utf8(v.pwszVal) : std::string{};
    PropVariantClear(&v);
    return s;
}

static std::string uidOf(IMMDevice *device) {
    LPWSTR id = nullptr;
    if (FAILED(device->GetId(&id)))
        return {};
    auto s = utf8(id);
    CoTaskMemFree(id);
    return s;
}

// Ask the output's adapter about its bus. Do not infer Bluetooth or USB
// from a product name, and do not enumerate capture or unrelated devices.
static std::string transportOf(IMMDeviceEnumerator *e, IMMDevice *d) {
    Com<IDeviceTopology> topology;
    Com<IConnector> connector;
    LPWSTR id = nullptr;
    if (SUCCEEDED(d->Activate(__uuidof(IDeviceTopology), CLSCTX_ALL, nullptr,
                              reinterpret_cast<void **>(&topology.ptr))) &&
        SUCCEEDED(topology->GetConnector(0, &connector.ptr)) &&
        SUCCEEDED(connector->GetDeviceIdConnectedTo(&id))) {
        Com<IMMDevice> adapter;
        HRESULT hr = e->GetDevice(id, &adapter.ptr);
        CoTaskMemFree(id);
        if (SUCCEEDED(hr)) {
            auto path = propertyText(adapter.ptr, PKEY_Device_InstanceId);
            for (auto &ch : path)
                if (ch >= 'a' && ch <= 'z')
                    ch -= 32;
            if (path.rfind("USB\\", 0) == 0)
                return "usb";
            if (path.rfind("BTH", 0) == 0)
                return "bluetooth";
        }
    }
    Com<IPropertyStore> p;
    PROPVARIANT v{};
    if (SUCCEEDED(d->OpenPropertyStore(STGM_READ, &p.ptr)) &&
        SUCCEEDED(p->GetValue(PKEY_AudioEndpoint_FormFactor, &v))) {
        auto form = v.vt == VT_UI4 ? v.ulVal : 0;
        PropVariantClear(&v);
        if (form == DigitalAudioDisplayDevice)
            return "hdmi";
        if (form == Headphones || form == Headset)
            return "headphones";
    }
    return "audio";
}

static void listOutputs() {
    check(CoInitializeEx(nullptr, COINIT_MULTITHREADED));
    {
        Com<IMMDeviceEnumerator> enumerator;
        check(CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL,
                               IID_PPV_ARGS(&enumerator.ptr)));
        Com<IMMDeviceCollection> outputs;
        check(enumerator->EnumAudioEndpoints(eRender, DEVICE_STATE_ACTIVE, &outputs.ptr));
        UINT count = 0;
        check(outputs->GetCount(&count));
        for (UINT i = 0; i < count; i++) {
            Com<IMMDevice> item;
            if (FAILED(outputs->Item(i, &item.ptr)))
                continue;
            announce(uidOf(item.ptr), propertyText(item.ptr, PKEY_Device_FriendlyName),
                     transportOf(enumerator.ptr, item.ptr));
        }
    }
    CoUninitialize();
}

// The notification object and its enumerator have process lifetime in the
// standalone watcher. COM callbacks never do device I/O themselves.
struct Observer final : IMMNotificationClient {
    ULONG STDMETHODCALLTYPE AddRef() override { return 2; }
    ULONG STDMETHODCALLTYPE Release() override { return 1; }
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void **p) override {
        if (!p)
            return E_POINTER;
        *p = nullptr;
        if (id != __uuidof(IUnknown) && id != __uuidof(IMMNotificationClient))
            return E_NOINTERFACE;
        *p = static_cast<IMMNotificationClient *>(this);
        AddRef();
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE OnDeviceAdded(LPCWSTR) override {
        inventoryChanged = true;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE OnDeviceRemoved(LPCWSTR) override {
        inventoryChanged = true;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE OnDeviceStateChanged(LPCWSTR, DWORD) override {
        inventoryChanged = true;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE OnDefaultDeviceChanged(EDataFlow, ERole, LPCWSTR) override { return S_OK; }
    HRESULT STDMETHODCALLTYPE OnPropertyValueChanged(LPCWSTR, const PROPERTYKEY k) override {
        if (k.pid == PKEY_Device_FriendlyName.pid && k.fmtid == PKEY_Device_FriendlyName.fmtid)
            inventoryChanged = true;
        return S_OK;
    }
};
static void observeOutputs() {
    check(CoInitializeEx(nullptr, COINIT_MULTITHREADED));
    static Observer observer;
    static Com<IMMDeviceEnumerator> devices;
    check(
        CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL, IID_PPV_ARGS(&devices.ptr)));
    devices->RegisterEndpointNotificationCallback(&observer);
}
static void idleObserver() { Sleep(500); }

struct Output {
    Render &r;
    std::thread worker;
    std::atomic<bool> stop{false}, failed{false};
    std::atomic<int> underruns{0};
    int volume = -1, muted = -1;
    us latency = 0;
    explicit Output(Render &render, const char *name, bool probe = false) : r(render) {
        if (!name || !*name)
            throw std::runtime_error("Select an explicit USB audio output");
        std::string needle(name);
        worker = std::thread([this, needle, probe] {
            try {
                check(CoInitializeEx(nullptr, COINIT_MULTITHREADED));
                run(needle, probe);
                CoUninitialize();
            } catch (const std::exception &e) {
                std::cerr << e.what() << std::endl;
                failed = true;
            }
        });
        if (probe) {
            worker.join();
            if (failed)
                throw std::runtime_error("Selected output unavailable");
        }
    }
    ~Output() {
        stop = true;
        if (worker.joinable())
            worker.join();
    }

    void run(const std::string &needle, bool probe) {
        Com<IMMDeviceEnumerator> enumerator;
        check(CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL,
                               IID_PPV_ARGS(&enumerator.ptr)));
        Com<IMMDeviceCollection> outputs;
        check(enumerator->EnumAudioEndpoints(eRender, DEVICE_STATE_ACTIVE, &outputs.ptr));
        UINT count = 0;
        check(outputs->GetCount(&count));
        Com<IMMDevice> device;
        for (UINT i = 0; i < count; ++i) {
            Com<IMMDevice> item;
            check(outputs->Item(i, &item.ptr));
            if (needle[0] == '@'
                    ? "@" + hexText(uidOf(item.ptr)) != needle
                    : propertyText(item.ptr, PKEY_Device_FriendlyName).find(needle) == std::string::npos)
                continue;
            if (device.ptr)
                throw std::runtime_error("Ambiguous output name");
            device.ptr = item.ptr;
            item.ptr = nullptr;
        }
        if (!device.ptr)
            throw std::runtime_error("Selected output not connected");
        if (probe)
            return;
        Com<IAudioEndpointVolume> level;
        if (SUCCEEDED(device->Activate(__uuidof(IAudioEndpointVolume), CLSCTX_ALL, nullptr,
                                       reinterpret_cast<void **>(&level.ptr)))) {
            float v;
            BOOL m;
            if (SUCCEEDED(level->GetMasterVolumeLevelScalar(&v)))
                volume = int(std::lround(v * 100));
            if (SUCCEEDED(level->GetMute(&m)))
                muted = m ? 1 : 0;
        }
        Com<IAudioClient> audio;
        check(device->Activate(__uuidof(IAudioClient), CLSCTX_ALL, nullptr,
                               reinterpret_cast<void **>(&audio.ptr)));
        WAVEFORMATEX *mix = nullptr;
        check(audio->GetMixFormat(&mix));
        const unsigned channels = mix->nChannels;
        r.rate = mix->nSamplesPerSec;
        bool floating = mix->wFormatTag == WAVE_FORMAT_IEEE_FLOAT ||
                        (mix->wFormatTag == WAVE_FORMAT_EXTENSIBLE && mix->cbSize >= 22 &&
                         reinterpret_cast<WAVEFORMATEXTENSIBLE *>(mix)->SubFormat ==
                             KSDATAFORMAT_SUBTYPE_IEEE_FLOAT);
        if (!floating || mix->wBitsPerSample != 32 || channels < 1 || r.rate < 8000)
            throw std::runtime_error("Unsupported Windows shared format");
        HRESULT hr = audio->Initialize(AUDCLNT_SHAREMODE_SHARED, AUDCLNT_STREAMFLAGS_NOPERSIST, 650000,
                                       0, mix, nullptr);
        CoTaskMemFree(mix);
        check(hr);
        UINT32 size;
        check(audio->GetBufferSize(&size));
        REFERENCE_TIME delay;
        if (SUCCEEDED(audio->GetStreamLatency(&delay)))
            latency = delay / 10;
        Com<IAudioRenderClient> sink;
        Com<IAudioClock> clock;
        check(audio->GetService(IID_PPV_ARGS(&sink.ptr)));
        check(audio->GetService(IID_PPV_ARGS(&clock.ptr)));
        UINT64 hz;
        check(clock->GetFrequency(&hz));
        if (!hz)
            throw std::runtime_error("No WASAPI clock");
        BYTE *p;
        check(sink->GetBuffer(size, &p));
        check(sink->ReleaseBuffer(size, AUDCLNT_BUFFERFLAGS_SILENT));
        check(audio->Start());
        double written = size;
        while (!stop.load()) {
            UINT32 padding;
            check(audio->GetCurrentPadding(&padding));
            UINT32 n = size - padding;
            if (!n) {
                Sleep(2);
                continue;
            }
            UINT64 pos, t;
            check(clock->GetPosition(&pos, &t));
            const double cursor = pos * r.rate / hz;
            const us now = nowUs();
            const double absolute = cursor + (now - double(t) / 10.) * r.rate / 1e6;
            if (!padding || std::abs(written - absolute - padding) > r.rate * .025) {
                if (r.epoch.load())
                    ++underruns;
                written = absolute + padding;
            }
            us when = us(std::llround(double(t) / 10. + (written - cursor) * 1e6 / r.rate));
            check(sink->GetBuffer(n, &p));
            r.fill(reinterpret_cast<float *>(p), n, channels, when);
            check(sink->ReleaseBuffer(n, 0));
            written += n;
        }
        check(audio->Stop());
    }
};
