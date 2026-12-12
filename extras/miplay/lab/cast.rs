// SPDX-License-Identifier: AGPL-3.0-only
//! Opt-in test sender. It accepts only an in-memory, bounded ADTS clip and
//! two opaque speaker IDs over stdio. No extra control server or volume writes.
use super::{browse, discover, select, CastConfig, CastSession, DELAY_MS};
use crate::audio::read_au;
use cozyting_core::{
    clock::now_us,
    session::{AuSource, CapturedAu, SILENT_AAC_LC_STEREO},
    timeline::encoder_pts_us,
};
use serde_json::{json, Value};
use std::{
    io::{self, BufRead, Read, Write},
    net::Ipv4Addr,
    sync::{mpsc, Arc},
    time::Duration,
};

struct Clip(std::vec::IntoIter<Vec<u8>>);
impl AuSource for Clip {
    fn next_au(&mut self) -> Option<CapturedAu> {
        Some(CapturedAu {
            aac: self
                .0
                .next()
                .unwrap_or_else(|| SILENT_AAC_LC_STEREO.to_vec()),
            capture_us: now_us(),
        })
    }
}

fn decode(mut data: &[u8]) -> io::Result<Clip> {
    let mut units = Vec::new();
    while let Some(au) = read_au(&mut data)? {
        units.push(au);
        if units.len() > 4218 {
            return Err(io::ErrorKind::InvalidData.into());
        }
    }
    if units.is_empty() {
        return Err(io::ErrorKind::InvalidData.into());
    }
    Ok(Clip(units.into_iter()))
}

// The receiver statistics refer to the last fully written frame, starting
// at index zero. Use the real TIME_OFFSET and the corrected PTS, rather
// than anchoring speakers on when an asynchronous start call returned.
fn epoch(offset: i64, pts: i64, written: u64) -> i64 {
    offset + pts - encoder_pts_us(written - 1)
}

fn sample(cast: &CastSession) -> Value {
    let stats = cast.stats();
    if !cast.is_running()
        || stats.len() != 2
        || stats.iter().any(|s| {
            s.phase != "streaming"
                || s.error.is_some()
                || s.reconnects != 0
                || s.time_offset_us.is_none()
                || s.aus_written == 0
                || s.last_pts_us.is_none()
        })
    {
        return json!({"error":"receiver unavailable"});
    }
    let rows = stats
        .iter()
        .map(|s| {
            json!({
                "epoch":epoch(s.time_offset_us.unwrap(),s.last_pts_us.unwrap(),s.aus_written),
                "written":s.aus_written,"timers":s.timer_requests,
                "volume":s.volume_now.or(s.volume_original)
            })
        })
        .collect::<Vec<_>>();
    json!({"receivers":rows, "time":now_us()})
}
struct Running {
    cast: Arc<CastSession>,
    beat: Option<mpsc::SyncSender<()>>,
    watchdog: Option<std::thread::JoinHandle<()>>,
}
impl Drop for Running {
    fn drop(&mut self) {
        self.beat.take();
        if let Some(worker) = self.watchdog.take() {
            let _ = worker.join();
        }
    }
}
fn start(ips: &[Ipv4Addr], clip: Clip) -> io::Result<Running> {
    let mut cfg = CastConfig {
        playback_delay_us: DELAY_MS as i64 * 1000,
        auto_reconnect: false,
        ..Default::default()
    };
    cfg.identity.source_name = "在听 · 同步测试".into();
    cfg.identity.ref_function = "multi_room".into();
    let (cast, _) = CastSession::start(ips, Box::new(clip), cfg)
        .map_err(|_| io::Error::other("MiPlay connection failed"))?;
    let cast = Arc::new(cast);
    let guard = cast.clone();
    let (tx, rx) = mpsc::sync_channel(1);
    let watchdog = std::thread::spawn(move || {
        while let Ok(()) = rx.recv_timeout(Duration::from_secs(7)) {}
        // Only one thread closes the sockets, including on EOF or timeout.
        guard.stop();
    });
    let running = Running {
        cast,
        beat: Some(tx),
        watchdog: Some(watchdog),
    };
    for _ in 0..80 {
        if sample(&running.cast).get("receivers").is_some() {
            return Ok(running);
        }
        std::thread::sleep(Duration::from_millis(5));
    }
    Err(io::Error::other("No audio on both MiPlay sockets"))
}

fn reply(value: Value) -> io::Result<()> {
    let mut out = io::stdout().lock();
    writeln!(out, "{value}")?;
    out.flush()
}

pub fn run() -> io::Result<()> {
    let mut input = io::stdin().lock();
    let mut staged = None;
    let mut active = None::<Running>;
    reply(json!({"boot":true,"time":now_us()}))?;
    loop {
        let mut line = String::new();
        if (&mut input).take(128).read_line(&mut line)? == 0 {
            break;
        }
        let fields = line.split_whitespace().collect::<Vec<_>>();
        match fields.as_slice() {
            ["ping"] => reply(json!({"time":now_us()}))?,
            ["prepare", members, count] if staged.is_none() && active.is_none() => {
                let size: usize = count.parse().unwrap_or_default();
                if !(1..=4_000_000).contains(&size)
                    || members.len() != 33
                    || !members
                        .split(',')
                        .all(|s| s.len() == 16 && s.bytes().all(|b| b.is_ascii_hexdigit()))
                {
                    return Err(io::ErrorKind::InvalidInput.into());
                }
                let mut data = vec![0; size];
                input.read_exact(&mut data)?;
                let clip = decode(&data)?;
                // This temporary sender has no discovery cache. Accumulate
                // separate bursts of replies, keeping only requested rooms.
                let requested = members.split(',').collect::<Vec<_>>();
                let found = discover(2, || {
                    discover(2, || {
                        let mut replies = browse(Ipv4Addr::UNSPECIFIED)?;
                        replies.retain(|id, _| requested.contains(&id.as_str()));
                        Ok(replies)
                    })
                })
                .map_err(|_| io::Error::other("Discovery failed"))?;
                let matched = select(&found, members)
                    .map_err(|_| io::Error::other("Two selected speakers required"))?;
                staged = Some((matched.into_values().collect::<Vec<_>>(), clip));
                reply(json!({"ready":true}))?;
            }
            ["start"] if staged.is_some() => {
                let (ips, clip) = staged.take().unwrap();
                let group = start(&ips, clip)?;
                reply(sample(&group.cast))?;
                active = Some(group);
            }
            ["stats"] if active.is_some() => {
                let group = active.as_ref().unwrap();
                if let Some(beat) = &group.beat {
                    let _ = beat.try_send(());
                }
                reply(sample(&group.cast))?;
            }
            ["stop"] => break,
            _ => return Err(io::ErrorKind::InvalidInput.into()),
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn last_frame_epoch_includes_pts_correction() {
        assert_eq!(epoch(3_000_000, 0, 1), 3_000_000);
        assert_eq!(epoch(3_000_000, encoder_pts_us(97) + 938, 98), 3_000_938);
        assert!(decode(&[]).is_err());
        assert!(decode(&[0; 88]).is_err());
    }
}
