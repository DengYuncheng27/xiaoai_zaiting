// SPDX-License-Identifier: AGPL-3.0-only
mod audio;
mod bridge;

fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    if let Some(arg) = std::env::args().nth(1) {
        #[cfg(feature = "desktop-lab")]
        if arg == "--desktop-lab" {
            return bridge::lab::run().map_err(Into::into);
        }
        if arg != "--check" {
            return Err("usage: zaiting-miplay [--check]".into());
        }
        audio::check()?;
        println!("MiPlay: MP3 to AAC self-test passed");
        return Ok(());
    }
    bridge::serve()
}
