//! voiceio 的跨平台 Rust 实现（供 Windows 与 Linux 使用）：
//! 基于 cpal 同步管理采集与播放，并在同一音频环路内执行 10ms 帧纯 Rust WebRTC AEC3
//! 回声消除。macOS 优先编译 swift/ 目录。

mod mygo;

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};
use mygo::*;
use std::collections::VecDeque;
use std::sync::{Arc, Condvar, Mutex};

// VoipAec3 内部 trait object 未标注 Send，但整个生命周期只在 Mutex 串行保护下访问。
struct SendAec(aec3::voip::VoipAec3);
unsafe impl Send for SendAec {}

pub fn make_engine() -> Result<Arc<dyn Engine>, Error> {
    Ok(Arc::new(CpalVoiceEngine))
}

struct CpalVoiceEngine;

impl Engine for CpalVoiceEngine {
    fn open(
        &self,
        _ctx: &Context,
        opts: StreamOptions,
        on_playback: Arc<dyn Fn(PlaybackEvent) + Send + Sync>,
    ) -> Result<Arc<dyn Session>, Error> {
        let sess = CpalSession::start(opts, on_playback)?;
        Ok(Arc::new(sess))
    }
}

struct CaptureRing {
    state: Mutex<RingState>,
    cv: Condvar,
    cap: usize,
}

struct RingState {
    buf: VecDeque<u8>,
    closed: bool,
}

impl CaptureRing {
    fn new(cap: usize) -> Self {
        Self {
            state: Mutex::new(RingState {
                buf: VecDeque::with_capacity(cap),
                closed: false,
            }),
            cv: Condvar::new(),
            cap,
        }
    }

    fn push_pcm16(&self, samples: &[i16]) {
        let mut st = self.state.lock().unwrap();
        if st.closed {
            return;
        }
        let need = samples.len() * 2;
        while st.buf.len() + need > self.cap && !st.buf.is_empty() {
            st.buf.pop_front();
        }
        for &s in samples {
            let b = s.to_le_bytes();
            st.buf.push_back(b[0]);
            st.buf.push_back(b[1]);
        }
        self.cv.notify_one();
    }

    fn read_into(&self, dst: &mut [u8], want: usize) -> Result<usize, Error> {
        let target = want.min(dst.len());
        let mut st = self.state.lock().unwrap();
        while st.buf.len() < target && !st.closed {
            st = self.cv.wait(st).unwrap();
        }
        if st.closed {
            return Err(VoiceioError::Closed.into());
        }
        for b in dst.iter_mut().take(target) {
            *b = st.buf.pop_front().unwrap_or(0);
        }
        Ok(target)
    }

    fn close(&self) {
        let mut st = self.state.lock().unwrap();
        st.closed = true;
        self.cv.notify_all();
    }
}

struct PlayChunk {
    gen: u64,
    utterance_id: u64,
    sentence_idx: i64,
    samples: Vec<f32>,
    offset: usize,
    final_chunk: bool,
    started_sent: bool,
}

struct PlayQueue {
    gen: u64,
    closed: bool,
    chunks: VecDeque<PlayChunk>,
    on_playback: Option<Arc<dyn Fn(PlaybackEvent) + Send + Sync>>,
}

struct CpalSession {
    opts: StreamOptions,
    caps: Capabilities,
    frame_bytes: usize,
    ring: Arc<CaptureRing>,
    play: Arc<Mutex<PlayQueue>>,
    _streams: Mutex<Vec<cpal::Stream>>,
}

// cpal::Stream 在部分平台非 Send，放在独立 holder 里由 Mutex 串行释放。
unsafe impl Send for CpalSession {}
unsafe impl Sync for CpalSession {}

impl CpalSession {
    fn start(
        opts: StreamOptions,
        on_playback: Arc<dyn Fn(PlaybackEvent) + Send + Sync>,
    ) -> Result<Self, Error> {
        let capture_rate = if opts.capture_rate > 0 { opts.capture_rate as usize } else { 16000 };
        let frame_samples = if opts.frame_samples > 0 { opts.frame_samples as usize } else { 512 };
        let ring = Arc::new(CaptureRing::new(capture_rate * 4));
        let play = Arc::new(Mutex::new(PlayQueue {
            gen: 1,
            closed: false,
            chunks: VecDeque::new(),
            on_playback: Some(on_playback),
        }));

        let host = cpal::default_host();
        let mut streams: Vec<cpal::Stream> = Vec::new();
        let use_aec = opts.enable_capture && opts.enable_playback && opts.enable_aec;
        let aec = if use_aec {
            Some(Arc::new(Mutex::new(SendAec(
                aec3::voip::VoipAec3::builder(capture_rate, 1, 1)
                    .enable_high_pass(true)
                    .build()
                    .map_err(|e| Error::other(format!("AEC3 初始化失败：{e:?}")))?,
            ))))
        } else {
            None
        };

        if opts.enable_playback {
            let out_dev = host
                .default_output_device()
                .ok_or_else(|| Error::from(VoiceioError::NoDevice))?;
            let out_cfg = out_dev
                .default_output_config()
                .map_err(|_| Error::from(VoiceioError::NoDevice))?;
            let out_rate = out_cfg.sample_rate().0 as usize;
            let out_channels = out_cfg.channels() as usize;
            let play_q = play.clone();
            let aec_render = aec.clone();
            let render_10ms = capture_rate / 100;
            let mut render_accum: Vec<f32> = Vec::with_capacity(render_10ms * 2);

            let out_stream = out_dev
                .build_output_stream(
                    &out_cfg.into(),
                    move |data: &mut [f32], _| {
                        let frames = data.len() / out_channels.max(1);
                        let mut mono_out = Vec::with_capacity(frames);
                        let mut events: Vec<PlaybackEvent> = Vec::new();
                        let cb_opt;
                        {
                            let mut q = play_q.lock().unwrap();
                            cb_opt = q.on_playback.clone();
                            let cur_gen = q.gen;
                            for f in 0..frames {
                                let mut s = 0.0f32;
                                while let Some(front) = q.chunks.front_mut() {
                                    if front.gen != cur_gen {
                                        q.chunks.pop_front();
                                        continue;
                                    }
                                    if !front.started_sent {
                                        front.started_sent = true;
                                        events.push(PlaybackEvent {
                                            generation: cur_gen,
                                            utterance_id: front.utterance_id,
                                            sentence_idx: front.sentence_idx,
                                            kind: "started".to_string(),
                                        });
                                    }
                                    if front.offset < front.samples.len() {
                                        s = front.samples[front.offset];
                                        front.offset += 1;
                                        if front.offset >= front.samples.len() {
                                            let fin = front.final_chunk;
                                            let uid = front.utterance_id;
                                            let idx = front.sentence_idx;
                                            q.chunks.pop_front();
                                            if fin {
                                                events.push(PlaybackEvent {
                                                    generation: cur_gen,
                                                    utterance_id: uid,
                                                    sentence_idx: idx,
                                                    kind: "finished".to_string(),
                                                });
                                            }
                                        }
                                        break;
                                    } else {
                                        q.chunks.pop_front();
                                    }
                                }
                                mono_out.push(s);
                                for ch in 0..out_channels {
                                    data[f * out_channels + ch] = s;
                                }
                            }
                        }
                        if let Some(ref aec_ref) = aec_render {
                            let resampled = resample_f32(&mono_out, out_rate, capture_rate);
                            render_accum.extend_from_slice(&resampled);
                            if let Ok(mut guard) = aec_ref.lock() {
                                while render_accum.len() >= render_10ms {
                                    let frame: Vec<f32> = render_accum.drain(..render_10ms).collect();
                                    let _ = guard.0.handle_render_frame(&frame);
                                }
                            }
                        }
                        if let Some(cb) = cb_opt {
                            for ev in events {
                                cb(ev);
                            }
                        }
                    },
                    |_err| {},
                    None,
                )
                .map_err(|e| Error::other(format!("打开播放流失败：{e}")))?;
            out_stream
                .play()
                .map_err(|e| Error::other(format!("启动播放流失败：{e}")))?;
            streams.push(out_stream);
        }

        if opts.enable_capture {
            let in_dev = host
                .default_input_device()
                .ok_or_else(|| Error::from(VoiceioError::NoDevice))?;
            let in_cfg = in_dev
                .default_input_config()
                .map_err(|_| Error::from(VoiceioError::NoDevice))?;
            let in_rate = in_cfg.sample_rate().0 as usize;
            let in_channels = in_cfg.channels() as usize;
            let ring_in = ring.clone();
            let aec_cap = aec.clone();
            let cap_10ms = capture_rate / 100;
            let mut cap_accum: Vec<f32> = Vec::with_capacity(cap_10ms * 2);

            let in_stream = in_dev
                .build_input_stream(
                    &in_cfg.into(),
                    move |data: &[f32], _| {
                        let frames = data.len() / in_channels.max(1);
                        let mut mono = Vec::with_capacity(frames);
                        for f in 0..frames {
                            mono.push(data[f * in_channels]);
                        }
                        let resampled = resample_f32(&mono, in_rate, capture_rate);
                        if let Some(ref aec_ref) = aec_cap {
                            cap_accum.extend_from_slice(&resampled);
                            let mut cleaned_all: Vec<i16> = Vec::new();
                            if let Ok(mut guard) = aec_ref.lock() {
                                let mut out_frame = vec![0.0f32; cap_10ms];
                                while cap_accum.len() >= cap_10ms {
                                    let frame: Vec<f32> = cap_accum.drain(..cap_10ms).collect();
                                    let _ = guard.0.process_capture_frame(&frame, false, &mut out_frame);
                                    for &v in &out_frame {
                                        cleaned_all.push((v.clamp(-1.0, 1.0) * 32767.0) as i16);
                                    }
                                }
                            }
                            if !cleaned_all.is_empty() {
                                ring_in.push_pcm16(&cleaned_all);
                            }
                        } else {
                            let pcm: Vec<i16> = resampled
                                .iter()
                                .map(|&v| (v.clamp(-1.0, 1.0) * 32767.0) as i16)
                                .collect();
                            ring_in.push_pcm16(&pcm);
                        }
                    },
                    |_err| {},
                    None,
                )
                .map_err(|e| Error::other(format!("打开采集流失败：{e}")))?;
            in_stream
                .play()
                .map_err(|e| Error::other(format!("启动采集流失败：{e}")))?;
            streams.push(in_stream);
        }

        let caps = Capabilities {
            aec_active: aec.is_some(),
            sample_rate: capture_rate as i64,
            degrade_note: String::new(),
        };
        Ok(Self {
            opts,
            caps,
            frame_bytes: frame_samples * 2,
            ring,
            play,
            _streams: Mutex::new(streams),
        })
    }
}

impl Session for CpalSession {
    fn capabilities(&self) -> Capabilities {
        self.caps.clone()
    }

    fn read_capture(&self, mut buf: Buffer) -> Result<i64, Error> {
        if !self.opts.enable_capture {
            return Err(VoiceioError::Closed.into());
        }
        let n = self.ring.read_into(buf.bytes_mut(), self.frame_bytes)?;
        Ok(n as i64)
    }

    fn enqueue_pcm(
        &self,
        generation: u64,
        utterance_id: u64,
        sentence_idx: i64,
        sample_rate: i64,
        pcm16: Vec<u8>,
        final_chunk: bool,
    ) -> Result<(), Error> {
        let mut q = self.play.lock().unwrap();
        if q.closed {
            return Err(VoiceioError::Closed.into());
        }
        if generation != q.gen || !self.opts.enable_playback {
            return Ok(());
        }
        let in_rate = if sample_rate > 0 { sample_rate as usize } else { 24000 };
        let mut floats = Vec::with_capacity(pcm16.len() / 2);
        for pair in pcm16.chunks_exact(2) {
            let v = i16::from_le_bytes([pair[0], pair[1]]);
            floats.push(v as f32 / 32768.0);
        }
        // 目标输出采用默认输出设备采样率；若无法得知则按 48000 兜底，cpal 回调侧消费。
        let target_rate = cpal::default_host()
            .default_output_device()
            .and_then(|d| d.default_output_config().ok())
            .map(|c| c.sample_rate().0 as usize)
            .unwrap_or(48000);
        let samples = resample_f32(&floats, in_rate, target_rate);
        q.chunks.push_back(PlayChunk {
            gen: generation,
            utterance_id,
            sentence_idx,
            samples,
            offset: 0,
            final_chunk,
            started_sent: false,
        });
        Ok(())
    }

    fn flush_playback(&self) -> Result<u64, Error> {
        let mut q = self.play.lock().unwrap();
        q.gen += 1;
        let next = q.gen;
        q.chunks.clear();
        let cb = q.on_playback.clone();
        drop(q);
        if let Some(cb) = cb {
            cb(PlaybackEvent {
                generation: next,
                utterance_id: 0,
                sentence_idx: 0,
                kind: "flushed".to_string(),
            });
        }
        Ok(next)
    }

    fn close(&self) -> Result<(), Error> {
        {
            let mut q = self.play.lock().unwrap();
            q.closed = true;
            q.chunks.clear();
            q.on_playback = None;
        }
        self.ring.close();
        self._streams.lock().unwrap().clear();
        Ok(())
    }
}

fn resample_f32(input: &[f32], in_rate: usize, out_rate: usize) -> Vec<f32> {
    if input.is_empty() || in_rate == 0 || out_rate == 0 || in_rate == out_rate {
        return input.to_vec();
    }
    let out_len = ((input.len() as f64) * (out_rate as f64) / (in_rate as f64)).round().max(1.0) as usize;
    let mut out = Vec::with_capacity(out_len);
    let step = (input.len().saturating_sub(1)) as f64 / (out_len.saturating_sub(1).max(1)) as f64;
    for i in 0..out_len {
        let pos = (i as f64) * step;
        let idx = (pos as usize).min(input.len() - 1);
        let next = (idx + 1).min(input.len() - 1);
        let frac = (pos - idx as f64) as f32;
        out.push(input[idx] + (input[next] - input[idx]) * frac);
    }
    out
}
