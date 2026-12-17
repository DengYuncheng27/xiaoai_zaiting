// SPDX-License-Identifier: AGPL-3.0-only
//! Feed one paced AAC timeline from an authorised MP3. No audio or URL on disk.
use cozyting_core::{
    clock::now_us,
    session::{AuSource, CapturedAu, SILENT_AAC_LC_STEREO},
    timeline::encoder_pts_us,
};
use std::{
    collections::VecDeque,
    io::{self, BufReader, Read, Write},
    process::{Command, Stdio},
    sync::{mpsc, Arc, Mutex},
    thread,
    time::{Duration, Instant},
};

pub const DELAY_MS: u64 = 1000;

/// Validate the same FFmpeg pipeline used by a cast, without a network
/// listener, a music account or any audio output. Empty bit reservoirs and
/// zero-length granules yield 32 silent MPEG-1 Layer III frames at 44.1 kHz.
pub fn check() -> io::Result<()> {
    let mut silence = [0u8; 417];
    silence[..4].copy_from_slice(&[0xff, 0xfb, 0x90, 0]);
    let mut t = Track::open(silence.repeat(32))?;
    for _ in 0..80 {
        t.frame();
        if t.end.is_some() {
            break;
        }
    }
    if t.failed || t.end.is_none() || !(37..=45).contains(&t.count) {
        return Err(io::ErrorKind::InvalidData.into());
    }
    Ok(())
}

// FFmpeg emits MPEG-4 AAC-LC, 48 kHz, stereo, one raw block, no CRC.
pub(crate) fn read_au(r: &mut impl Read) -> io::Result<Option<Vec<u8>>> {
    let mut h = [0; 7];
    if r.read(&mut h[..1])? == 0 {
        return Ok(None);
    }
    r.read_exact(&mut h[1..])?;
    let n = ((h[3] as usize & 3) << 11) | ((h[4] as usize) << 3) | ((h[5] as usize) >> 5);
    if h[0] != 0xff
        || h[1] != 0xf1
        || (h[2] & 0xfd) != 0x4c
        || h[3] >> 6 != 2
        || h[6] & 3 != 0
        || n <= 7
    {
        return Err(io::ErrorKind::InvalidData.into());
    }
    let mut frame = vec![0; n - 7];
    r.read_exact(&mut frame)?;
    Ok(Some(frame))
}

enum Packet {
    Audio(Vec<u8>),
    End,
}

pub struct Track {
    pub delay_ms: u64,
    paused: bool,
    pub first_after_change: Option<i64>,
    rx: mpsc::Receiver<Packet>,
    first: Option<Vec<u8>>,
    count: u64,
    // Match an actual receiver write to its frame in this song. A receiver
    // joining late and a skip on a reused cast both have unrelated counters.
    captures: VecDeque<(i64, u64)>,
    end: Option<Instant>,
    pub failed: bool,
}

impl Track {
    pub fn open(mp3: Vec<u8>) -> io::Result<Self> {
        let mut cmd = Command::new("ffmpeg");
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            cmd.creation_flags(0x08000000);
        }
        let mut child = cmd
            .args([
                "-v",
                "error",
                "-nostdin",
                "-protocol_whitelist",
                "pipe",
                "-f",
                "mp3",
                "-i",
                "pipe:0",
                "-map",
                "0:a:0",
                "-vn",
                "-ac",
                "2",
                "-ar",
                "48000",
                "-c:a",
                "aac",
                "-profile:a",
                "aac_low",
                "-b:a",
                "192k",
                "-f",
                "adts",
                "pipe:1",
            ])
            .env_remove("ZAITING_MIPLAY_TOKEN")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .spawn()?;
        let mut input = child.stdin.take().unwrap();
        let mut output = BufReader::new(child.stdout.take().unwrap());
        // Backpressure bounds the transcode to a few seconds of audio. Replacing
        // the receiver closes the pipe even when the encoder is ahead of us.
        let (tx, rx) = mpsc::sync_channel(96);
        thread::spawn(move || {
            let writer = thread::spawn(move || input.write_all(&mp3));
            let complete = loop {
                match read_au(&mut output) {
                    Ok(Some(au)) => {
                        if tx.send(Packet::Audio(au)).is_err() {
                            break false;
                        }
                    }
                    Ok(None) => break true,
                    Err(_) => break false,
                }
            };
            if !complete {
                let _ = child.kill();
            }
            drop(output);
            let success = child.wait().is_ok_and(|s| s.success());
            if writer.join().is_ok_and(|r| r.is_ok()) && complete && success {
                let _ = tx.send(Packet::End);
            }
        });
        let Ok(Packet::Audio(first)) = rx.recv_timeout(Duration::from_secs(6)) else {
            return Err(io::ErrorKind::InvalidData.into());
        };
        Ok(Self {
            delay_ms: DELAY_MS,
            paused: false,
            first_after_change: None,
            rx,
            first: Some(first),
            count: 0,
            captures: VecDeque::with_capacity(96),
            end: None,
            failed: false,
        })
    }

    pub fn hold(&mut self, pause: bool) {
        self.paused = pause;
        self.first_after_change = None;
    }

    fn frame(&mut self) -> Vec<u8> {
        if self.paused {
            return SILENT_AAC_LC_STEREO.to_vec();
        }
        if self.end.is_none() {
            match self
                .first
                .take()
                .map(Packet::Audio)
                .map(Ok)
                .unwrap_or_else(|| self.rx.recv_timeout(Duration::from_millis(60)))
            {
                Ok(Packet::Audio(frame)) => {
                    self.count += 1;
                    return frame;
                }
                Ok(Packet::End) => self.end = Some(Instant::now()),
                Err(mpsc::RecvTimeoutError::Timeout) => (),
                Err(_) => {
                    self.failed = true;
                    self.end = Some(Instant::now());
                }
            }
        }
        // Keep the clock running while the last buffered notes play out.
        SILENT_AAC_LC_STEREO.to_vec()
    }
    pub fn elapsed_ms(&self) -> u64 {
        let tail = self.end.map_or(0, |t| t.elapsed().as_millis() as u64);
        (encoder_pts_us(self.count) as u64 / 1000)
            .saturating_sub(self.delay_ms.saturating_sub(tail))
    }
    pub fn done(&self) -> bool {
        self.end
            .is_some_and(|t| t.elapsed() >= Duration::from_millis(self.delay_ms + 200))
    }
    pub fn origin(&self, capture: i64, pts: i64, offset: i64) -> Option<i64> {
        self.captures
            .iter()
            .rev()
            .find(|(t, _)| *t == capture)
            .map(|(_, index)| offset + pts - encoder_pts_us(*index))
    }
}

#[derive(Clone)]
pub struct Music(pub Arc<Mutex<Track>>);
impl AuSource for Music {
    fn next_au(&mut self) -> Option<CapturedAu> {
        let mut track = self.0.lock().ok()?;
        let index = track.count;
        let aac = track.frame();
        let capture_us = now_us().max(track.captures.back().map_or(0, |(t, _)| t + 1));
        if track.paused || track.count > index {
            track.first_after_change.get_or_insert(capture_us);
        }
        if track.count > index {
            if track.captures.len() == 96 {
                track.captures.pop_front();
            }
            track.captures.push_back((capture_us, index));
        }
        Some(CapturedAu { aac, capture_us })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn clock_drains_before_completion_and_resets() {
        let (tx, rx) = mpsc::sync_channel(2);
        tx.send(Packet::Audio(vec![2])).unwrap();
        tx.send(Packet::End).unwrap();
        let mut track = Track {
            delay_ms: DELAY_MS,
            paused: false,
            first_after_change: None,
            rx,
            first: Some(vec![1]),
            count: 0,
            captures: VecDeque::from([(9, 0), (18, 1)]),
            end: None,
            failed: false,
        };
        assert_eq!(
            track.origin(18, 800_000 + encoder_pts_us(1), 1_000_003),
            Some(1_800_003)
        );
        assert_eq!(track.origin(8, 0, 0), None);
        assert_eq!(track.frame(), [1]);
        track.hold(true);
        for _ in 0..64 {
            assert_eq!(track.frame(), SILENT_AAC_LC_STEREO);
        }
        assert_eq!(track.count, 1);
        assert!(!track.done());
        track.hold(false);
        assert_eq!(track.frame(), [2]);
        assert_eq!(track.elapsed_ms(), 0);
        track.count = 150;
        assert_eq!(track.elapsed_ms(), 2200);
        assert_eq!(track.frame(), SILENT_AAC_LC_STEREO);
        assert!(!track.done());
        track.end = Some(Instant::now() - Duration::from_secs(2));
        assert!(track.done());
        assert_eq!(track.elapsed_ms(), 3200);
        assert!(!track.failed);
    }

    #[test]
    fn lost_encoder_cannot_signal_normal_end() {
        let (tx, rx) = mpsc::sync_channel(1);
        drop(tx);
        let mut track = Track {
            delay_ms: DELAY_MS,
            paused: false,
            first_after_change: None,
            rx,
            first: None,
            count: 0,
            captures: VecDeque::new(),
            end: None,
            failed: false,
        };
        assert_eq!(track.frame(), SILENT_AAC_LC_STEREO);
        assert!(track.failed);
    }

    #[test]
    #[ignore = "requires ffmpeg with libmp3lame and the native AAC encoder"]
    fn ffmpeg_converts_and_rejects_bad_input() {
        check().unwrap();
        let result = Command::new("ffmpeg")
            .args([
                "-nostdin",
                "-v",
                "error",
                "-f",
                "lavfi",
                "-i",
                "anullsrc=r=44100:cl=stereo",
                "-t",
                "3",
                "-c:a",
                "libmp3lame",
                "-f",
                "mp3",
                "pipe:1",
            ])
            .output()
            .unwrap();
        assert!(result.status.success());
        let mut track = Track::open(result.stdout).unwrap();
        for _ in 0..200 {
            assert!(!track.frame().is_empty());
            if track.end.is_some() {
                break;
            }
        }
        assert!(track.end.is_some() && !track.failed);
        assert!((139..150).contains(&track.count));
        assert!(Track::open(vec![0; 4096]).is_err());
    }

    #[test]
    fn adts_frames() {
        let frame = [0xff, 0xf1, 0x4c, 0x80, 0x01, 0x3f, 0xfc, 1, 2];
        let mut input = &frame[..];
        assert_eq!(read_au(&mut input).unwrap(), Some(vec![1, 2]));
        assert_eq!(read_au(&mut input).unwrap(), None);
        for n in 1..9 {
            assert!(read_au(&mut &frame[..n]).is_err());
        }
        for k in [0, 1, 2, 3, 6] {
            let mut bad = frame;
            bad[k] ^= if k == 3 { 128 } else { 1 };
            assert!(read_au(&mut &bad[..]).is_err());
        }
    }
}
