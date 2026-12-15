//! sherpac 的跨平台 Rust 实现：动态加载 ~/.jagent/voice 下的 libsherpa-onnx-c-api，
//! 常驻内存持有 Silero VAD、SenseVoice ASR 与 Kokoro-82M TTS 实例。

mod ffi;
mod mygo;

use ffi::Api;
use mygo::*;
use std::ffi::{c_float, c_void, CStr, CString};
use std::path::Path;
use std::ptr;
use std::sync::mpsc::{self, SyncSender};
use std::sync::{Arc, Mutex};

pub fn make_loader() -> Result<Arc<dyn Loader>, Error> {
    Ok(Arc::new(DynamicLoader))
}

struct DynamicLoader;

impl Loader for DynamicLoader {
    fn load(&self, cfg: RuntimeConfig) -> Result<Arc<dyn Engine>, Error> {
        let path = Path::new(&cfg.lib_path);
        if cfg.lib_path.trim().is_empty() || !path.exists() {
            return Err(SherpacError::LoadFailed.into());
        }
        let api = unsafe { Api::load(path) }.map_err(|_| Error::from(SherpacError::LoadFailed))?;
        let ver = unsafe {
            let p = (api.get_version_str)();
            if p.is_null() {
                String::new()
            } else {
                CStr::from_ptr(p).to_string_lossy().into_owned()
            }
        };
        let expected = cfg.expected_ver.trim().trim_start_matches('v');
        let actual = ver.trim().trim_start_matches('v');
        if !expected.is_empty() && !actual.starts_with(expected) {
            return Err(SherpacError::VersionMismatch.into());
        }
        let threads = if cfg.threads > 0 {
            cfg.threads as i32
        } else {
            (std::thread::available_parallelism()
                .map(|n| n.get())
                .unwrap_or(2)
                / 2)
                .max(1) as i32
        };
        Ok(Arc::new(LoadedEngine {
            api: Mutex::new(Some(Arc::new(api))),
            version: ver,
            threads,
        }))
    }
}

struct LoadedEngine {
    api: Mutex<Option<Arc<Api>>>,
    version: String,
    threads: i32,
}

impl LoadedEngine {
    fn api(&self) -> Result<Arc<Api>, Error> {
        self.api
            .lock()
            .unwrap()
            .clone()
            .ok_or_else(|| Error::from(SherpacError::LoadFailed))
    }
}

impl Engine for LoadedEngine {
    fn close(&self) -> Result<(), Error> {
        *self.api.lock().unwrap() = None;
        Ok(())
    }

    fn version(&self) -> String {
        self.version.clone()
    }

    fn new_vad(&self, cfg: VADConfig) -> Result<Arc<dyn VAD>, Error> {
        let api = self.api()?;
        let model = opt_cstring(&cfg.model_path)?;
        let provider = opt_cstring("cpu")?;
        let mut raw = ffi::zero_vad_config();
        raw.silero_vad.model = ffi::c_str_ptr(&model);
        raw.silero_vad.threshold = if cfg.threshold > 0.0 { cfg.threshold } else { 0.5 };
        raw.silero_vad.min_silence_duration = if cfg.min_silence_sec > 0.0 {
            cfg.min_silence_sec
        } else {
            0.25
        };
        raw.silero_vad.min_speech_duration = if cfg.min_speech_sec > 0.0 {
            cfg.min_speech_sec
        } else {
            0.15
        };
        raw.silero_vad.window_size = if cfg.window_size > 0 {
            cfg.window_size as i32
        } else {
            512
        };
        raw.silero_vad.max_speech_duration = 30.0;
        raw.sample_rate = if cfg.sample_rate > 0 {
            cfg.sample_rate as i32
        } else {
            16000
        };
        raw.num_threads = 1;
        raw.provider = ffi::c_str_ptr(&provider);
        raw.debug = 0;

        let ptr = unsafe { (api.create_vad)(&raw, 30.0) };
        if ptr.is_null() {
            return Err(SherpacError::ModelFailed.into());
        }
        Ok(Arc::new(VadHandle {
            api,
            state: Mutex::new(VadState {
                ptr: Some(SendPtr(ptr)),
                prev_active: false,
            }),
        }))
    }

    fn new_asr(&self, cfg: ASRConfig) -> Result<Arc<dyn ASR>, Error> {
        let api = self.api()?;
        let model = opt_cstring(&cfg.model_path)?;
        let tokens = opt_cstring(&cfg.tokens_path)?;
        let lang = opt_cstring(if cfg.language.trim().is_empty() {
            "auto"
        } else {
            cfg.language.trim()
        })?;
        let provider = opt_cstring("cpu")?;
        let decoding = opt_cstring("greedy_search")?;

        let mut raw = ffi::zero_offline_recognizer_config();
        raw.feat_config.sample_rate = 16000;
        raw.feat_config.feature_dim = 80;
        raw.model_config.tokens = ffi::c_str_ptr(&tokens);
        raw.model_config.num_threads = self.threads;
        raw.model_config.debug = 0;
        raw.model_config.provider = ffi::c_str_ptr(&provider);
        raw.model_config.sense_voice.model = ffi::c_str_ptr(&model);
        raw.model_config.sense_voice.language = ffi::c_str_ptr(&lang);
        raw.model_config.sense_voice.use_itn = if cfg.use_itn { 1 } else { 0 };
        raw.decoding_method = ffi::c_str_ptr(&decoding);

        let ptr = unsafe { (api.create_offline_recognizer)(&raw) };
        if ptr.is_null() {
            return Err(SherpacError::ModelFailed.into());
        }
        Ok(Arc::new(AsrHandle {
            api,
            ptr: Mutex::new(Some(SendPtr(ptr))),
        }))
    }

    fn new_tts(&self, cfg: TTSConfig) -> Result<Arc<dyn TTS>, Error> {
        let api = self.api()?;
        let model = opt_cstring(&cfg.model_path)?;
        let voices = opt_cstring(&cfg.voices_path)?;
        let tokens = opt_cstring(&cfg.tokens_path)?;
        let lexicon = opt_cstring(&cfg.lexicon)?;
        let rule_fsts = opt_cstring(&cfg.rule_fsts)?;
        let lang = opt_cstring(&cfg.lang)?;
        let provider = opt_cstring("cpu")?;

        let mut raw = ffi::zero_tts_config();
        raw.model.num_threads = self.threads;
        raw.model.debug = 0;
        raw.model.provider = ffi::c_str_ptr(&provider);
        raw.model.kokoro.model = ffi::c_str_ptr(&model);
        raw.model.kokoro.voices = ffi::c_str_ptr(&voices);
        raw.model.kokoro.tokens = ffi::c_str_ptr(&tokens);
        raw.model.kokoro.lexicon = ffi::c_str_ptr(&lexicon);
        raw.model.kokoro.lang = ffi::c_str_ptr(&lang);
        raw.model.kokoro.length_scale = if cfg.length_scale > 0.0 {
            cfg.length_scale
        } else {
            1.0
        };
        raw.rule_fsts = ffi::c_str_ptr(&rule_fsts);
        raw.max_num_sentences = if cfg.max_num_sentences > 0 {
            cfg.max_num_sentences as i32
        } else {
            1
        };
        raw.silence_scale = if cfg.silence_scale > 0.0 {
            cfg.silence_scale
        } else {
            0.2
        };

        let ptr = unsafe { (api.create_offline_tts)(&raw) };
        if ptr.is_null() {
            return Err(SherpacError::ModelFailed.into());
        }
        let sample_rate = unsafe { (api.tts_sample_rate)(ptr) } as i64;
        let num_speakers = unsafe { (api.tts_num_speakers)(ptr) } as i64;
        Ok(Arc::new(TtsHandle {
            api,
            ptr: Arc::new(Mutex::new(Some(SendPtr(ptr)))),
            sample_rate,
            num_speakers,
            silence_scale: raw.silence_scale,
        }))
    }
}

struct SendPtr<T>(*const T);
unsafe impl<T> Send for SendPtr<T> {}
unsafe impl<T> Sync for SendPtr<T> {}

struct VadState {
    ptr: Option<SendPtr<ffi::SherpaOnnxVoiceActivityDetector>>,
    prev_active: bool,
}

struct VadHandle {
    api: Arc<Api>,
    state: Mutex<VadState>,
}

impl VAD for VadHandle {
    fn close(&self) -> Result<(), Error> {
        let mut st = self.state.lock().unwrap();
        if let Some(p) = st.ptr.take() {
            unsafe { (self.api.destroy_vad)(p.0) };
        }
        Ok(())
    }

    fn feed(&self, pcm16: Vec<u8>) -> Result<bool, Error> {
        let mut st = self.state.lock().unwrap();
        let Some(ref p) = st.ptr else {
            return Err(SherpacError::ModelFailed.into());
        };
        let samples = pcm16_to_f32(&pcm16);
        if samples.is_empty() {
            return Ok(st.prev_active);
        }
        unsafe {
            (self.api.vad_accept_waveform)(p.0, samples.as_ptr(), samples.len() as i32);
            let active = (self.api.vad_detected)(p.0) != 0;
            // 段结束时清空内部完成队列，防止长通话持续累积语音段内存。
            if st.prev_active && !active {
                (self.api.vad_clear)(p.0);
            }
            st.prev_active = active;
            Ok(active)
        }
    }

    fn reset(&self) -> Result<(), Error> {
        let mut st = self.state.lock().unwrap();
        if let Some(ref p) = st.ptr {
            unsafe {
                (self.api.vad_reset)(p.0);
                (self.api.vad_clear)(p.0);
            }
        }
        st.prev_active = false;
        Ok(())
    }
}

impl Drop for VadHandle {
    fn drop(&mut self) {
        let _ = self.close();
    }
}

struct AsrHandle {
    api: Arc<Api>,
    ptr: Mutex<Option<SendPtr<ffi::SherpaOnnxOfflineRecognizer>>>,
}

impl ASR for AsrHandle {
    fn close(&self) -> Result<(), Error> {
        let mut guard = self.ptr.lock().unwrap();
        if let Some(p) = guard.take() {
            unsafe { (self.api.destroy_offline_recognizer)(p.0) };
        }
        Ok(())
    }

    fn decode(&self, ctx: &Context, pcm16: Vec<u8>) -> Result<String, Error> {
        if ctx.is_canceled() {
            return Err(Error::Canceled);
        }
        let samples = pcm16_to_f32(&pcm16);
        if samples.is_empty() {
            return Ok(String::new());
        }
        let guard = self.ptr.lock().unwrap();
        let Some(ref p) = *guard else {
            return Err(SherpacError::ModelFailed.into());
        };
        unsafe {
            let stream = (self.api.create_offline_stream)(p.0);
            if stream.is_null() {
                return Err(SherpacError::ModelFailed.into());
            }
            (self.api.accept_waveform_offline)(stream, 16000, samples.as_ptr(), samples.len() as i32);
            (self.api.decode_offline_stream)(p.0, stream);
            let res = (self.api.get_offline_stream_result)(stream);
            let text = if !res.is_null() && !(*res).text.is_null() {
                CStr::from_ptr((*res).text)
                    .to_string_lossy()
                    .trim()
                    .to_string()
            } else {
                String::new()
            };
            if !res.is_null() {
                (self.api.destroy_offline_recognizer_result)(res);
            }
            (self.api.destroy_offline_stream)(stream);
            Ok(text)
        }
    }
}

impl Drop for AsrHandle {
    fn drop(&mut self) {
        let _ = self.close();
    }
}

struct TtsHandle {
    api: Arc<Api>,
    ptr: Arc<Mutex<Option<SendPtr<ffi::SherpaOnnxOfflineTts>>>>,
    sample_rate: i64,
    num_speakers: i64,
    silence_scale: f32,
}

struct TtsCallbackCtx {
    tx: SyncSender<Result<Vec<u8>, Error>>,
}

unsafe extern "C" fn tts_progress_trampoline(
    samples: *const c_float,
    n: i32,
    _p: c_float,
    arg: *mut c_void,
) -> i32 {
    let res = std::panic::catch_unwind(|| {
        if arg.is_null() || samples.is_null() || n <= 0 {
            return 1;
        }
        let ctx = &*(arg as *const TtsCallbackCtx);
        let slice = std::slice::from_raw_parts(samples, n as usize);
        let mut out = Vec::with_capacity(slice.len() * 2);
        for &s in slice {
            let v = (s.clamp(-1.0, 1.0) * 32767.0) as i16;
            out.extend_from_slice(&v.to_le_bytes());
        }
        if ctx.tx.send(Ok(out)).is_ok() {
            1
        } else {
            // Go 侧迭代 break 或 ctx 取消已丢弃 Receiver：返回 0 中止后续批次。
            0
        }
    });
    res.unwrap_or(0)
}

impl TTS for TtsHandle {
    fn close(&self) -> Result<(), Error> {
        let mut guard = self.ptr.lock().unwrap();
        if let Some(p) = guard.take() {
            unsafe { (self.api.destroy_offline_tts)(p.0) };
        }
        Ok(())
    }

    fn sample_rate(&self) -> i64 {
        self.sample_rate
    }

    fn num_speakers(&self) -> i64 {
        self.num_speakers
    }

    fn synthesize(
        &self,
        _ctx: &Context,
        text: String,
        speaker_id: i64,
        speed: f32,
    ) -> Stream<Result<Vec<u8>, Error>> {
        let (tx, rx) = mpsc::sync_channel::<Result<Vec<u8>, Error>>(4);
        let api = self.api.clone();
        let ptr_arc = self.ptr.clone();
        let silence_scale = self.silence_scale;

        std::thread::spawn(move || {
            let Ok(c_text) = CString::new(text) else {
                let _ = tx.send(Err(SherpacError::ModelFailed.into()));
                return;
            };
            let guard = ptr_arc.lock().unwrap();
            let Some(ref p) = *guard else {
                let _ = tx.send(Err(SherpacError::ModelFailed.into()));
                return;
            };
            let mut gen_cfg = ffi::zero_generation_config();
            gen_cfg.sid = speaker_id.max(0) as i32;
            gen_cfg.speed = if speed > 0.0 { speed } else { 1.0 };
            gen_cfg.silence_scale = silence_scale;

            let cb_ctx = TtsCallbackCtx { tx };
            let audio = unsafe {
                (api.tts_generate_with_config)(
                    p.0,
                    c_text.as_ptr(),
                    &gen_cfg,
                    Some(tts_progress_trampoline),
                    (&cb_ctx as *const TtsCallbackCtx) as *mut c_void,
                )
            };
            if !audio.is_null() {
                unsafe { (api.destroy_tts_generated_audio)(audio) };
            }
            // drop(cb_ctx) 自动关闭 tx，结束 stream。
        });

        stream_of(rx.into_iter())
    }
}

impl Drop for TtsHandle {
    fn drop(&mut self) {
        let _ = self.close();
    }
}

fn opt_cstring(s: &str) -> Result<Option<CString>, Error> {
    let trimmed = s.trim();
    if trimmed.is_empty() {
        return Ok(None);
    }
    CString::new(trimmed)
        .map(Some)
        .map_err(|_| SherpacError::ModelFailed.into())
}

fn pcm16_to_f32(pcm16: &[u8]) -> Vec<f32> {
    let mut out = Vec::with_capacity(pcm16.len() / 2);
    for pair in pcm16.chunks_exact(2) {
        let v = i16::from_le_bytes([pair[0], pair[1]]);
        out.push(v as f32 / 32768.0);
    }
    out
}
