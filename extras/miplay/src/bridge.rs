// SPDX-License-Identifier: AGPL-3.0-only
//! Optional, host-side sender. Only accepts MP3 bytes and opaque room IDs.
//! A container's private address cannot receive the speakers' reverse connections.
#[cfg(feature = "desktop-lab")]
use crate::audio::DELAY_MS;
use crate::audio::{Music, Track};
use base64::{engine::general_purpose::STANDARD, Engine};
use cozyting_core::{
    discovery,
    session::{CastConfig, CastSession},
};
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use std::{
    collections::BTreeMap,
    env,
    net::{Ipv4Addr, SocketAddr, UdpSocket},
    sync::{Arc, Mutex},
    time::{Duration, Instant},
};
use tiny_http::{Header, Method, Request, Response, Server};

#[cfg(feature = "desktop-lab")]
#[path = "../lab/cast.rs"]
pub mod lab;

type Devices = BTreeMap<String, Ipv4Addr>;
type Result<T> = std::result::Result<T, u16>;
const MAX_BODY: usize = 32 << 20;
const SOLO_DELAY_MS: u64 = 150;
const HOLD: Duration = Duration::from_secs(120);
const TTL: Duration = Duration::from_secs(25);
const RESUME_WINDOW: Duration = Duration::from_secs(45);

fn room_id(txt: &str) -> Option<String> {
    let bytes = STANDARD.decode(txt).ok()?;
    // Binary metadata before the JSON can itself contain a '{' byte.
    bytes
        .iter()
        .enumerate()
        .filter(|(_, c)| **c == b'{')
        .find_map(|(start, _)| {
            let obj = serde_json::Deserializer::from_slice(&bytes[start..])
                .into_iter::<Value>()
                .next()?
                .ok()?;
            let id = obj.get("mico")?.get("device_id")?.as_str()?;
            if id.is_empty() {
                return None;
            }
            Some(format!("{:x}", Sha256::digest(id.as_bytes()))[..16].to_owned())
        })
}

// Speakers may answer different multicast queries, especially over Wi-Fi.
// Each browse sends two queries 160 ms apart, then waits up to 600 ms plus
// the socket timeout (300 ms). Three attempts fit the UI's 5 s deadline.
fn discover(expected: usize, mut browse: impl FnMut() -> Result<Devices>) -> Result<Devices> {
    let mut found = Devices::new();
    for _ in 0..3 {
        for (id, ip) in browse()? {
            // DHCP may have reassigned an address between observations.
            found.retain(|_, old| *old != ip);
            found.insert(id, ip);
        }
        if found.len() >= expected.max(2) {
            break;
        }
    }
    Ok(found)
}

fn receiver(d: discovery::Speaker) -> Option<(String, Ipv4Addr)> {
    let ip = d.ipv4.filter(|a| a.is_private())?;
    let apps: Vec<u32> = serde_json::from_str(d.apps_raw()).ok()?;
    if !d.is_mi_connect() || !apps.contains(&5) {
        return None;
    }
    Some((room_id(d.txt.get("appsData")?)?, ip))
}

fn browse(local: Ipv4Addr) -> Result<Devices> {
    Ok(discovery::browse(local, Duration::from_millis(600))
        .map_err(|err| {
            // Only a numeric OS error, never a device, address or token.
            if let cozyting_core::Error::Io(e) = err {
                eprintln!(
                    "MiPlay discovery OS error: {}",
                    e.raw_os_error().unwrap_or(0)
                );
            }
            503u16
        })?
        .into_iter()
        .filter_map(receiver)
        .collect())
}

// An AP can drop multicast while unicast still works. Ask only recently
// discovered receivers missed in this scan. Never add a cached address on
// its own: require a fresh reply from that address with the same device ID.
fn confirm_missing(
    local: Ipv4Addr,
    previous: &Devices,
    found: &mut Devices,
) -> std::io::Result<()> {
    let mut pending = previous
        .iter()
        .filter(|(id, ip)| !found.contains_key(*id) && !found.values().any(|a| a == *ip))
        .take(8)
        .map(|(id, ip)| (*ip, id))
        .collect::<BTreeMap<_, _>>();
    if pending.is_empty() {
        return Ok(());
    }
    let sock = UdpSocket::bind((local, 0))?;
    let query = discovery::build_ptr_query(discovery::SERVICE_MI_CONNECT);
    for ip in pending.keys() {
        let _ = sock.send_to(&query, (*ip, discovery::MDNS_PORT));
    }
    let end = Instant::now() + Duration::from_millis(450);
    let mut buf = [0u8; 16 * 1024];
    while !pending.is_empty() {
        let left = end.saturating_duration_since(Instant::now());
        if left.is_zero() {
            break;
        }
        sock.set_read_timeout(Some(left))?;
        let Ok((n, SocketAddr::V4(src))) = sock.recv_from(&mut buf) else {
            break;
        };
        let Some(id) = pending.get(src.ip()) else {
            continue;
        };
        if matches_reply(&buf[..n], *src.ip(), id) {
            found.insert((*id).clone(), *src.ip());
            pending.remove(src.ip());
        }
    }
    Ok(())
}

fn matches_reply(packet: &[u8], src: Ipv4Addr, id: &str) -> bool {
    discovery::parse_response(packet, discovery::SERVICE_MI_CONNECT, Some(src))
        .into_iter()
        .filter_map(receiver)
        .any(|(name, ip)| name == id && ip == src)
}

fn select(devices: &Devices, members: &str) -> Result<Devices> {
    let mut group = Devices::new();
    for name in members.split(',') {
        if name.is_empty() || group.len() >= 8 || group.contains_key(name) {
            return Err(400);
        }
        let ip = *devices.get(name).ok_or(409u16)?;
        if group.values().any(|a| *a == ip) {
            return Err(409);
        }
        group.insert(name.to_string(), ip);
    }
    Ok(group)
}

// Commit only after the new receivers have written a frame. Even a failed
// add can have scheduled reconnection, so explicitly remove all attempted
// additions on failure. Never close or restart an unchanged receiver.
fn edit_receivers(
    old: &Devices,
    next: &Devices,
    add: impl Fn(Ipv4Addr) -> bool + Sync,
    ready: impl FnOnce() -> bool,
    remove: impl Fn(Ipv4Addr),
) -> Result<()> {
    if next.is_empty() || next.len() > 8 {
        return Err(400);
    }
    if next
        .iter()
        .any(|(id, ip)| old.iter().any(|(k, v)| (id == k) != (ip == v)))
    {
        return Err(409);
    }
    let joining = next
        .iter()
        .filter(|(id, _)| !old.contains_key(*id))
        .map(|(_, ip)| *ip)
        .collect::<Vec<_>>();
    let joined = std::thread::scope(|s| {
        let jobs = joining
            .iter()
            .map(|ip| s.spawn(|| add(*ip)))
            .collect::<Vec<_>>();
        jobs.into_iter()
            .map(|j| j.join().unwrap_or(false))
            .fold(true, |ok, v| ok & v)
    });
    if !joined || !ready() {
        for ip in joining {
            remove(ip);
        }
        return Err(502);
    }
    for (id, ip) in old {
        if !next.contains_key(id) {
            remove(*ip);
        }
    }
    Ok(())
}

fn streaming(cast: &CastSession, members: &Devices) -> bool {
    let deadline = Instant::now() + Duration::from_secs(2);
    while cast.is_running() {
        let stats = cast.stats();
        if members.values().all(|ip| {
            stats.iter().any(|s| {
                s.ip == ip.to_string()
                    && s.phase == "streaming"
                    && s.error.is_none()
                    && s.aus_written > 0
            })
        }) {
            return true;
        }
        if Instant::now() >= deadline {
            break;
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    false
}

struct Active {
    key: String,
    members: Devices,
    cast: CastSession,
    music: Music,
    touched: Instant,
    paused: bool,
}
impl Drop for Active {
    fn drop(&mut self) {
        self.cast.stop();
    }
}
impl Active {
    fn start(key: &str, members: Devices, track: Track) -> Result<Self> {
        let mut cfg = CastConfig {
            playback_delay_us: track.delay_ms as i64 * 1000,
            ..Default::default()
        };
        cfg.identity.source_name = "在听".into();
        cfg.identity.ref_function = "multi_room".into();
        let music = Music(Arc::new(Mutex::new(track)));
        let ips = members.values().copied().collect::<Vec<_>>();
        let (cast, initial) =
            CastSession::start(&ips, Box::new(music.clone()), cfg).map_err(|_| 502u16)?;
        if initial
            .iter()
            .filter(|s| s.phase == "streaming" && s.error.is_none())
            .count()
            != members.len()
        {
            cast.stop();
            return Err(502);
        }
        // A successful control handshake alone does not mean the audio
        // socket accepted a frame. Wait for every receiver's first write.
        if !streaming(&cast, &members) {
            cast.stop();
            return Err(502);
        }
        Ok(Self {
            key: key.into(),
            members,
            cast,
            music,
            touched: Instant::now(),
            paused: false,
        })
    }

    fn change_members(&mut self, members: Devices) -> Result<Value> {
        let result = edit_receivers(
            &self.members,
            &members,
            |ip| self.cast.add_receiver(ip).is_ok(),
            || streaming(&self.cast, &members),
            |ip| self.cast.remove_receiver(ip),
        );
        self.touched = Instant::now();
        result?;
        self.members = members;
        self.status()
    }

    // OH1P can drop the whole connection on native PAUSE. Instead freeze
    // the decoder cursor and preserve the receiver clock with silent AAC.
    // Wait for a write from the new state, not just an open connection.
    fn transport(&mut self, pause: bool) -> Result<Value> {
        if self.members.len() != 1 {
            return Err(409);
        }
        if self.paused == pause {
            return self.status();
        }
        self.music.0.lock().map_err(|_| 502u16)?.hold(pause);
        let deadline = Instant::now() + Duration::from_millis(400);
        while Instant::now() < deadline {
            let first = self.music.0.lock().map_err(|_| 502u16)?.first_after_change;
            if let Some(first) = first {
                if self
                    .cast
                    .stats()
                    .iter()
                    .any(|s| s.error.is_none() && s.last_capture_us.is_some_and(|at| at >= first))
                {
                    self.paused = pause;
                    return self.status();
                }
            }
            std::thread::sleep(Duration::from_millis(3));
        }
        Err(502)
    }

    fn status(&mut self) -> Result<Value> {
        if !self.cast.is_running() {
            return Err(502);
        }
        let mut levels = BTreeMap::new();
        let mut frames = BTreeMap::new();
        let stats = self.cast.stats();
        for (id, ip) in &self.members {
            if let Some(s) = stats.iter().find(|s| {
                s.ip == ip.to_string()
                    && s.phase == "streaming"
                    && s.error.is_none()
                    && s.aus_written > 0
            }) {
                frames.insert(id, s.aus_written);
                levels.insert(
                    id,
                    s.volume_now
                        .or(s.volume_original)
                        .map(i32::from)
                        .unwrap_or(-1),
                );
            }
        }
        let track = self.music.0.lock().map_err(|_| 502u16)?;
        if track.failed || levels.is_empty() {
            return Err(502);
        }
        // The app and the sender can live in different OSes (Docker on Mac).
        // Send a relative time, never a wall clock or an estimated playhead.
        let origin = stats
            .iter()
            .filter(|s| s.phase == "streaming" && s.error.is_none())
            .filter_map(|s| Some((s.last_capture_us?, s.last_pts_us?, s.time_offset_us?)))
            .filter_map(|(c, pts, o)| track.origin(c, pts, o).map(|t| (c, t)))
            .max_by_key(|(c, _)| *c)
            .map(|(_, t)| t - cozyting_core::clock::now_us());
        self.touched = Instant::now();
        Ok(
            json!({"paused":self.paused,"elapsed":track.elapsed_ms(),"startInUs":origin,"done":track.done(),"levels":levels,"frames":frames,
                "members":self.members.keys().collect::<Vec<_>>()}),
        )
    }
}

fn field<'a>(req: &'a Request, key: &'static str) -> &'a str {
    req.headers()
        .iter()
        .find(|h| h.field.equiv(key))
        .map(|h| h.value.as_str())
        .unwrap_or("")
}

struct Bridge {
    local: Ipv4Addr,
    cached: Option<(Instant, Devices)>,
    stopped: Option<(Instant, Devices)>,
    active: Option<Active>,
}
impl Bridge {
    // Receivers can briefly disappear from mDNS after CLOSE. A seek or quick
    // resume may reuse a confirmed address, but never override a newer mapping.
    fn known(&self) -> Devices {
        if let Some(a) = self.active.as_ref().filter(|a| a.cast.is_running()) {
            return a.members.clone();
        }
        let Some((then, devices)) = self
            .stopped
            .as_ref()
            .filter(|(t, _)| t.elapsed() < RESUME_WINDOW)
        else {
            return Devices::new();
        };
        let mut confirmed = devices.clone();
        if let Some((_, newer)) = self.cached.as_ref().filter(|(t, _)| t > then) {
            confirmed.retain(|id, ip| !newer.iter().any(|(d, addr)| (d == id) != (addr == ip)));
        }
        confirmed
    }

    fn devices(&mut self) -> Result<&Devices> {
        if self
            .cached
            .as_ref()
            .is_none_or(|(at, d)| d.len() < 2 || at.elapsed() > Duration::from_secs(5))
        {
            let mut recent = self
                .cached
                .as_ref()
                .filter(|(at, _)| at.elapsed() < Duration::from_secs(90))
                .map(|(_, d)| d);
            let mut found = discover(recent.map_or(0, Devices::len), || {
                let mut result = browse(self.local)?;
                if let Some(previous) = recent.take() {
                    let _ = confirm_missing(self.local, previous, &mut result);
                }
                Ok(result)
            })?;
            for (id, ip) in self.known() {
                if !found.values().any(|a| *a == ip) {
                    found.entry(id).or_insert(ip);
                }
            }
            self.cached = Some((Instant::now(), found));
        }
        Ok(&self.cached.as_ref().unwrap().1)
    }

    fn expire(&mut self) {
        if self
            .active
            .as_ref()
            .is_some_and(|s| s.touched.elapsed() > if s.paused { HOLD } else { TTL })
        {
            self.active.take();
        }
    }

    fn handle(&mut self, req: &mut Request, solo: bool) -> Result<Value> {
        let path = if solo {
            req.url().strip_prefix("/v1/solo/")
        } else {
            req.url().strip_prefix("/v1/")
        }
        .ok_or(404u16)?;
        if req.method() == &Method::Get && path == "devices" {
            return Ok(json!({"devices":self.devices()?.keys().collect::<Vec<_>>()}));
        }
        let key = field(req, "X-Stream").to_string();
        if key.len() != 32 || !key.bytes().all(|b| b.is_ascii_hexdigit()) {
            return Err(400);
        }
        if req.method() == &Method::Post && path == "play" {
            let n = req
                .body_length()
                .filter(|n| *n > 0 && *n <= MAX_BODY)
                .ok_or(413u16)?;
            // A live group already has working connections. A missed mDNS
            // announcement must not interrupt a skip or a seek.
            let ids = field(req, "X-Members");
            let members = match select(&self.known(), ids) {
                Ok(m) => m,
                Err(_) if solo => {
                    select(&self.cached.as_ref().ok_or(424u16)?.1, ids).map_err(|_| 424u16)?
                }
                Err(_) => select(self.devices()?, ids)?,
            };
            let mut bytes = vec![0; n];
            req.as_reader().read_exact(&mut bytes).map_err(|_| 400u16)?;
            let mut track = Track::open(bytes).map_err(|_| if solo { 424u16 } else { 422u16 })?;
            if solo {
                if members.len() != 1 {
                    return Err(409);
                }
                track.delay_ms = SOLO_DELAY_MS;
            }
            if let Some(a) = self
                .active
                .as_mut()
                .filter(|a| a.members == members && a.cast.is_running())
            {
                // Keep one clock and one connection per speaker across skips and seeks.
                *a.music.0.lock().map_err(|_| 502u16)? = track;
                a.key = key.clone();
                a.paused = false;
            } else {
                self.active.take();
                self.stopped = None;
                self.active = Some(
                    Active::start(&key, members, track)
                        .inspect_err(|_| self.cached = None)
                        // A failed start has closed every attempted socket. Only a
                        // cold solo request may safely try another transport.
                        .map_err(|e| if solo { 424 } else { e })?,
                );
            }
            let result = self.active.as_mut().unwrap().status();
            if result.is_err() {
                self.active.take();
            }
            return result;
        }
        if req.method() == &Method::Post && !solo && path == "members" {
            if self
                .active
                .as_ref()
                .is_none_or(|a| a.key != key || !a.cast.is_running())
            {
                return Err(404);
            }
            let ids = field(req, "X-Members");
            let members = match select(&self.known(), ids) {
                Ok(m) => m,
                Err(_) => select(self.devices()?, ids)?,
            };
            return self.active.as_mut().unwrap().change_members(members);
        }
        let a = self
            .active
            .as_mut()
            .filter(|a| a.key == key)
            .ok_or(404u16)?;
        match (req.method(), path) {
            (&Method::Get, "status") => a.status(),
            (&Method::Post, "pause" | "resume") if solo => {
                let result = a.transport(path == "pause");
                if result.is_err() {
                    // Dropping this exact session also stops the decoder. A
                    // pause can then commit its saved position; a resume must
                    // reopen from the saved frame, never leave two casts.
                    if a.cast.is_running() {
                        self.stopped = Some((Instant::now(), a.members.clone()));
                    }
                    self.active.take();
                    return Err(404);
                }
                result
            }
            (&Method::Post, "stop") => {
                if a.cast.is_running() {
                    self.stopped = Some((Instant::now(), a.members.clone()));
                }
                self.active.take();
                Ok(json!({}))
            }
            (&Method::Post, "volume") => {
                let v = field(req, "X-Volume")
                    .parse::<u8>()
                    .ok()
                    .filter(|v| *v <= 100)
                    .ok_or(400u16)?;
                let member = field(req, "X-Member");
                let target = if member.is_empty() {
                    None
                } else {
                    Some(*a.members.get(member).ok_or(400u16)?)
                };
                let replies = a.cast.set_volume(target, v);
                let expected = if target.is_some() { 1 } else { a.members.len() };
                if replies.len() != expected || replies.iter().any(|(_, r)| r.is_err()) {
                    return Err(502);
                }
                a.status()
            }
            _ => Err(404),
        }
    }
}

// Discovery must never sit in front of pause/resume in the HTTP loop.
// Keep only freshly confirmed mappings. No music or accounts are involved.
type Snapshot = Option<(Instant, Devices)>;
fn nearby(local: Ipv4Addr) -> Arc<Mutex<Snapshot>> {
    let cache = Arc::new(Mutex::new(None));
    let writer = Arc::clone(&cache);
    std::thread::spawn(move || {
        let mut last = Devices::new();
        loop {
            if let Ok(mut found) = browse(local) {
                let _ = confirm_missing(local, &last, &mut found);
                last = found.clone();
                *writer.lock().unwrap() = Some((Instant::now(), found));
            }
            std::thread::sleep(if last.is_empty() {
                Duration::from_secs(4)
            } else {
                Duration::from_secs(15)
            });
        }
    });
    cache
}

#[derive(Default)]
struct Rooms(BTreeMap<String, Bridge>);
impl Rooms {
    fn expire(&mut self) {
        self.0.retain(|_, b| {
            b.expire();
            b.active.is_some() || !b.known().is_empty()
        });
    }

    fn handle(
        &mut self,
        group: &mut Bridge,
        req: &mut Request,
        nearby: &Mutex<Snapshot>,
    ) -> Result<Value> {
        let ids = field(req, "X-Members").to_owned();
        if !req.url().starts_with("/v1/solo/") {
            if req.method() == &Method::Post && matches!(req.url(), "/v1/play" | "/v1/members") {
                // Validate the entire selection before releasing any paused cast.
                if ids.split(',').any(|id| {
                    self.0
                        .get(id)
                        .and_then(|b| b.active.as_ref())
                        .is_some_and(|a| !a.paused)
                }) {
                    return Err(409);
                }
                for id in ids.split(',') {
                    self.0.remove(id);
                }
            }
            return group.handle(req, false);
        }
        let snapshot = nearby
            .lock()
            .map_err(|_| 503u16)?
            .clone()
            .filter(|(at, _)| at.elapsed() < Duration::from_secs(35));
        if req.method() == &Method::Get
            && matches!(req.url(), "/v1/solo/ready" | "/v1/solo/devices")
        {
            let (_, devices) = snapshot.ok_or(503u16)?;
            return Ok(json!({"devices": devices.keys().collect::<Vec<_>>()}));
        }
        if req.method() == &Method::Post && req.url() == "/v1/solo/play" {
            if ids.len() != 16 || !ids.bytes().all(|b| b.is_ascii_hexdigit()) {
                return Err(400);
            }
            if group
                .active
                .as_ref()
                .is_some_and(|a| a.members.contains_key(&ids))
            {
                return Err(409);
            }
            if !self.0.contains_key(&ids) && self.0.len() >= 8 {
                return Err(424);
            }
            let slot = self.0.entry(ids).or_insert_with(|| Bridge {
                local: group.local,
                cached: None,
                stopped: None,
                active: None,
            });
            slot.cached = snapshot;
            return slot.handle(req, true);
        }
        // Commands carry a random stream key. An obsolete pause or stop
        // cannot reach a replacement song or a different room.
        let key = field(req, "X-Stream");
        let slot = self
            .0
            .values_mut()
            .find(|b| b.active.as_ref().is_some_and(|a| a.key == key))
            .ok_or(404u16)?;
        slot.handle(req, true)
    }
}

pub fn serve() -> std::result::Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let key_file = env::var_os("ZAITING_MIPLAY_TOKEN_FILE");
    let token = match &key_file {
        Some(path) => std::fs::read_to_string(path)?.trim().to_owned(),
        None => env::var("ZAITING_MIPLAY_TOKEN")?,
    };
    if token.len() < 32 || !token.bytes().all(|b| b.is_ascii_graphic()) {
        return Err(
            "ZAITING_MIPLAY_TOKEN requires at least 32 printable non-space ASCII characters".into(),
        );
    }
    let authorization = format!("Bearer {token}");
    let local = env::var("ZAITING_MIPLAY_INTERFACE")
        .unwrap_or_else(|_| "0.0.0.0".into())
        .parse()?;
    let port = env::var("ZAITING_MIPLAY_PORT")
        .unwrap_or_else(|_| "18563".into())
        .parse::<u16>()?;
    let server = Server::http((Ipv4Addr::LOCALHOST, port))?;
    let bound = server
        .server_addr()
        .to_ip()
        .ok_or("invalid listener")?
        .port();
    if port == 0 || key_file.is_some() {
        // A temporary instance or login agent reports readiness only after
        // successfully binding its own loopback listener.
        use std::io::Write;
        writeln!(std::io::stdout(), "{bound}")?;
        std::io::stdout().flush()?;
    }
    let create = || Bridge {
        local,
        cached: None,
        stopped: None,
        active: None,
    };
    let mut bridge = create();
    let mut solo = Rooms::default();
    let nearby = nearby(local);
    eprintln!("在听 · 妙播发送端已启动（本机端口 {bound}）");
    loop {
        bridge.expire();
        solo.expire();
        let Some(mut req) = server.recv_timeout(Duration::from_millis(500))? else {
            continue;
        };
        let result = if field(&req, "Authorization") != authorization {
            Err(403)
        } else {
            solo.handle(&mut bridge, &mut req, &nearby)
        };
        let (code, body) = match result {
            Ok(value) => (200, value),
            Err(code) => (code, json!({})),
        };
        let _ = req.respond(
            Response::from_string(body.to_string())
                .with_status_code(code)
                .with_header(Header::from_bytes("Content-Type", "application/json").unwrap()),
        );
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn solo_snapshot_and_room_isolation() {
        use tiny_http::TestRequest;
        let a = "0123456789abcdef";
        let b = "fedcba9876543210";
        let device = Devices::from([(a.into(), Ipv4Addr::LOCALHOST)]);
        let create = || Bridge {
            local: Ipv4Addr::UNSPECIFIED,
            cached: None,
            active: None,
            stopped: None,
        };
        let mut group = create();
        let mut rooms = Rooms::default();
        let snapshot = Mutex::new(Some((Instant::now(), device.clone())));
        let ready = || TestRequest::new().with_path("/v1/solo/ready").into();
        assert_eq!(
            rooms.handle(&mut group, &mut ready(), &snapshot),
            Ok(json!({"devices":[a]}))
        );
        let play = |id: &str| {
            TestRequest::new()
                .with_method(Method::Post)
                .with_path("/v1/solo/play")
                .with_header(Header::from_bytes("X-Members", id).unwrap())
                .with_header(Header::from_bytes("X-Stream", "1".repeat(32)).unwrap())
                .with_body("test")
                .into()
        };
        let mut first = create();
        first.stopped = Some((Instant::now(), device.clone()));
        rooms.0.insert(a.into(), first);
        assert_eq!(rooms.handle(&mut group, &mut play(b), &snapshot), Err(424));
        assert_eq!(
            rooms.handle(&mut group, &mut play(&format!("{a},{b}")), &snapshot),
            Err(400)
        );
        rooms.expire();
        assert_eq!(rooms.0.len(), 1);
        assert_eq!(rooms.0[a].known(), device);
        *snapshot.lock().unwrap() = Some((Instant::now() - Duration::from_secs(60), device));
        assert_eq!(rooms.handle(&mut group, &mut ready(), &snapshot), Err(503));
    }

    #[test]
    fn direct_reply_must_advertise_miplay_and_match_the_original_receiver() {
        let mut packet = vec![0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0];
        packet.extend_from_slice(b"\x03box\x0b_mi-connect\x04_udp\x05local\x00");
        packet.extend_from_slice(&[0, 16, 0, 1, 0, 0, 0, 30]);
        let data = format!(
            "appsData={}",
            STANDARD.encode(br#"{"mico":{"device_id":"abc"}}"#)
        );
        packet.extend_from_slice(&((data.len() + 10) as u16).to_be_bytes());
        packet.extend_from_slice(b"\x08apps=[5]");
        packet.push(data.len() as u8);
        packet.extend_from_slice(data.as_bytes());
        let addr = Ipv4Addr::new(10, 1, 0, 1);
        let id = "ba7816bf8f01cfea";
        assert!(matches_reply(&packet, addr, id));
        assert!(!matches_reply(&packet, addr, "old"));
        assert!(!matches_reply(&packet, Ipv4Addr::LOCALHOST, id));
        let at = packet.len() - data.len() - 3;
        packet[at] = b'6';
        assert!(!matches_reply(&packet, addr, id));
        assert!(!matches_reply(&packet[..15], addr, id));
    }

    #[test]
    fn combines_fresh_replies_and_retries_a_missing_speaker() {
        let a = Ipv4Addr::new(10, 1, 0, 1);
        let b = Ipv4Addr::new(10, 1, 0, 2);
        let c = Ipv4Addr::new(10, 1, 0, 3);
        let mut replies = [
            Devices::from([("stale".into(), a)]),
            Devices::from([("x".into(), a), ("y".into(), b)]),
            Devices::from([("z".into(), c)]),
        ]
        .into_iter();
        let all = discover(3, || Ok(replies.next().unwrap())).unwrap();
        assert_eq!(all.len(), 3);
        assert_eq!(all["x"], a);
        assert!(!all.contains_key("stale"));
        let mut calls = 0;
        assert_eq!(
            discover(2, || {
                calls += 1;
                Ok(all.clone())
            })
            .unwrap(),
            all
        );
        assert_eq!(calls, 1);
        calls = 0;
        let one = discover(0, || {
            calls += 1;
            Ok(Devices::from([("x".into(), a)]))
        })
        .unwrap();
        assert_eq!(calls, 3);
        assert_eq!(one.len(), 1);
    }

    #[test]
    fn resume_uses_only_recent_uncontested_addresses() {
        let d = Devices::from([
            ("a".into(), Ipv4Addr::new(10, 1, 0, 1)),
            ("b".into(), Ipv4Addr::new(10, 1, 0, 2)),
        ]);
        let mut b = Bridge {
            local: Ipv4Addr::UNSPECIFIED,
            cached: None,
            stopped: Some((Instant::now() - Duration::from_secs(2), d.clone())),
            active: None,
        };
        assert_eq!(b.known(), d);
        b.cached = Some((Instant::now(), Devices::from([("x".into(), d["a"])])));
        assert!(!b.known().contains_key("a"));
        assert_eq!(b.known()["b"], d["b"]);
        b.cached = Some((
            Instant::now(),
            Devices::from([("a".into(), Ipv4Addr::new(10, 1, 0, 4))]),
        ));
        assert!(!b.known().contains_key("a"));
        b.stopped = Some((Instant::now() - RESUME_WINDOW, d));
        assert!(b.known().is_empty());
    }

    #[test]
    fn identity_and_selection() {
        let id =
            room_id(&STANDARD.encode(b"\x81\0\x01{\"mico\":{\"device_id\":\"abc\"}}\0")).unwrap();
        assert_eq!(id, "ba7816bf8f01cfea");
        assert!(room_id("invalid").is_none());
        let d = Devices::from([
            ("a".into(), Ipv4Addr::new(10, 0, 0, 2)),
            ("b".into(), Ipv4Addr::new(10, 0, 0, 3)),
        ]);
        assert_eq!(select(&d, "b,a").unwrap(), d);
        assert_eq!(select(&d, "a").unwrap().len(), 1);
        for s in ["a,a", "", "a,", "b,c", "a,127.0.0.1"] {
            assert!(select(&d, s).is_err());
        }
    }

    #[test]
    fn membership_changes_leave_unchanged_receivers_alone() {
        let (a, b, c) = (
            Ipv4Addr::new(10, 1, 0, 1),
            Ipv4Addr::new(10, 1, 0, 2),
            Ipv4Addr::new(10, 1, 0, 3),
        );
        let both = Devices::from([("a".into(), a), ("b".into(), b)]);
        let solo = Devices::from([("a".into(), a)]);
        let other = Devices::from([("c".into(), c)]);
        let removed = Mutex::new(Vec::new());
        let remove = |ip| removed.lock().unwrap().push(ip);
        edit_receivers(
            &both,
            &solo,
            |_| panic!("existing speaker reconnected"),
            || true,
            remove,
        )
        .unwrap();
        assert_eq!(*removed.lock().unwrap(), [b]);
        edit_receivers(&solo, &both, |ip| ip == b, || true, remove).unwrap();
        assert_eq!(*removed.lock().unwrap(), [b]);
        assert_eq!(
            edit_receivers(&both, &other, |_| false, || true, remove),
            Err(502)
        );
        assert_eq!(
            edit_receivers(&both, &other, |_| true, || false, remove),
            Err(502)
        );
        assert_eq!(*removed.lock().unwrap(), [b, c, c]);
        assert_eq!(
            edit_receivers(&both, &Devices::new(), |_| true, || true, remove),
            Err(400)
        );
        assert_eq!(
            edit_receivers(
                &both,
                &Devices::from([("x".into(), a)]),
                |_| true,
                || true,
                remove
            ),
            Err(409)
        );
        assert_eq!(*removed.lock().unwrap(), [b, c, c]);
    }
}
