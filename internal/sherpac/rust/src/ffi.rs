//! sherpa-onnx v2.0.4 C API 的精确 #[repr(C)] 结构体与动态加载符号表。
//! 所有结构体字段顺序与类型严格逐行对照：
//! ~/.jagent/voice/engine/v2.0.4/include/sherpa-onnx/c-api/c-api.h

#![allow(non_camel_case_types, dead_code)]

use libloading::Library;
use std::ffi::{c_char, c_float, c_int, c_void};
use std::path::Path;
use std::ptr;

// Opaque C handles.
pub enum SherpaOnnxOfflineRecognizer {}
pub enum SherpaOnnxOfflineStream {}
pub enum SherpaOnnxVoiceActivityDetector {}
pub enum SherpaOnnxOfflineTts {}

#[repr(C)]
pub struct SherpaOnnxFeatureConfig {
    pub sample_rate: i32,
    pub feature_dim: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTransducerModelConfig {
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub joiner: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineParaformerModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineNemoEncDecCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineWhisperModelConfig {
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub language: *const c_char,
    pub task: *const c_char,
    pub tail_paddings: i32,
    pub enable_token_timestamps: i32,
    pub enable_segment_timestamps: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTdnnModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineLMConfig {
    pub model: *const c_char,
    pub scale: c_float,
}

#[repr(C)]
pub struct SherpaOnnxOfflineSenseVoiceModelConfig {
    pub model: *const c_char,
    pub language: *const c_char,
    pub use_itn: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineMoonshineModelConfig {
    pub preprocessor: *const c_char,
    pub encoder: *const c_char,
    pub uncached_decoder: *const c_char,
    pub cached_decoder: *const c_char,
    pub merged_decoder: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineFireRedAsrModelConfig {
    pub encoder: *const c_char,
    pub decoder: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineDolphinModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineZipformerCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineCanaryModelConfig {
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub src_lang: *const c_char,
    pub tgt_lang: *const c_char,
    pub use_pnc: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineWenetCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineOmnilingualAsrCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineMedAsrCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineFunASRNanoModelConfig {
    pub encoder_adaptor: *const c_char,
    pub llm: *const c_char,
    pub embedding: *const c_char,
    pub tokenizer: *const c_char,
    pub system_prompt: *const c_char,
    pub user_prompt: *const c_char,
    pub max_new_tokens: i32,
    pub temperature: c_float,
    pub top_p: c_float,
    pub seed: i32,
    pub language: *const c_char,
    pub itn: i32,
    pub hotwords: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineFireRedAsrCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineQwen3ASRModelConfig {
    pub conv_frontend: *const c_char,
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub tokenizer: *const c_char,
    pub max_total_len: i32,
    pub max_new_tokens: i32,
    pub temperature: c_float,
    pub top_p: c_float,
    pub seed: i32,
    pub hotwords: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineCohereTranscribeModelConfig {
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub language: *const c_char,
    pub use_punct: i32,
    pub use_itn: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineW2vBertCtcModelConfig {
    pub model: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxKaldiModelConfig {
    pub model_dir: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineModelConfig {
    pub transducer: SherpaOnnxOfflineTransducerModelConfig,
    pub paraformer: SherpaOnnxOfflineParaformerModelConfig,
    pub nemo_ctc: SherpaOnnxOfflineNemoEncDecCtcModelConfig,
    pub whisper: SherpaOnnxOfflineWhisperModelConfig,
    pub tdnn: SherpaOnnxOfflineTdnnModelConfig,
    pub tokens: *const c_char,
    pub num_threads: i32,
    pub debug: i32,
    pub provider: *const c_char,
    pub model_type: *const c_char,
    pub modeling_unit: *const c_char,
    pub bpe_vocab: *const c_char,
    pub telespeech_ctc: *const c_char,
    pub sense_voice: SherpaOnnxOfflineSenseVoiceModelConfig,
    pub moonshine: SherpaOnnxOfflineMoonshineModelConfig,
    pub fire_red_asr: SherpaOnnxOfflineFireRedAsrModelConfig,
    pub dolphin: SherpaOnnxOfflineDolphinModelConfig,
    pub zipformer_ctc: SherpaOnnxOfflineZipformerCtcModelConfig,
    pub canary: SherpaOnnxOfflineCanaryModelConfig,
    pub wenet_ctc: SherpaOnnxOfflineWenetCtcModelConfig,
    pub omnilingual: SherpaOnnxOfflineOmnilingualAsrCtcModelConfig,
    pub medasr: SherpaOnnxOfflineMedAsrCtcModelConfig,
    pub funasr_nano: SherpaOnnxOfflineFunASRNanoModelConfig,
    pub fire_red_asr_ctc: SherpaOnnxOfflineFireRedAsrCtcModelConfig,
    pub qwen3_asr: SherpaOnnxOfflineQwen3ASRModelConfig,
    pub cohere_transcribe: SherpaOnnxOfflineCohereTranscribeModelConfig,
    pub w2v_bert_ctc: SherpaOnnxOfflineW2vBertCtcModelConfig,
    pub kaldi: SherpaOnnxKaldiModelConfig,
}

#[repr(C)]
pub struct SherpaOnnxHomophoneReplacerConfig {
    pub dict_dir: *const c_char,
    pub lexicon: *const c_char,
    pub rule_fsts: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineCtcFstDecoderConfig {
    pub graph: *const c_char,
    pub max_active: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineRecognizerConfig {
    pub feat_config: SherpaOnnxFeatureConfig,
    pub model_config: SherpaOnnxOfflineModelConfig,
    pub lm_config: SherpaOnnxOfflineLMConfig,
    pub decoding_method: *const c_char,
    pub max_active_paths: i32,
    pub hotwords_file: *const c_char,
    pub hotwords_score: c_float,
    pub rule_fsts: *const c_char,
    pub rule_fars: *const c_char,
    pub blank_penalty: c_float,
    pub hr: SherpaOnnxHomophoneReplacerConfig,
    pub ctc_fst_decoder_config: SherpaOnnxOfflineCtcFstDecoderConfig,
}

#[repr(C)]
pub struct SherpaOnnxOfflineRecognizerResult {
    pub text: *const c_char,
    pub timestamps: *mut c_float,
    pub count: i32,
    pub tokens: *const c_char,
    pub tokens_arr: *const *const c_char,
    pub json: *const c_char,
    pub lang: *const c_char,
    pub emotion: *const c_char,
    pub event: *const c_char,
    pub durations: *mut c_float,
    pub ys_log_probs: *mut c_float,
    pub segment_timestamps: *const c_float,
    pub segment_durations: *const c_float,
    pub segment_texts: *const c_char,
    pub segment_texts_arr: *const *const c_char,
    pub segment_count: i32,
}

#[repr(C)]
pub struct SherpaOnnxSileroVadModelConfig {
    pub model: *const c_char,
    pub threshold: c_float,
    pub min_silence_duration: c_float,
    pub min_speech_duration: c_float,
    pub window_size: i32,
    pub max_speech_duration: c_float,
}

#[repr(C)]
pub struct SherpaOnnxTenVadModelConfig {
    pub model: *const c_char,
    pub threshold: c_float,
    pub min_silence_duration: c_float,
    pub min_speech_duration: c_float,
    pub window_size: i32,
    pub max_speech_duration: c_float,
}

#[repr(C)]
pub struct SherpaOnnxVadModelConfig {
    pub silero_vad: SherpaOnnxSileroVadModelConfig,
    pub sample_rate: i32,
    pub num_threads: i32,
    pub provider: *const c_char,
    pub debug: i32,
    pub ten_vad: SherpaOnnxTenVadModelConfig,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsVitsModelConfig {
    pub model: *const c_char,
    pub lexicon: *const c_char,
    pub tokens: *const c_char,
    pub data_dir: *const c_char,
    pub noise_scale: c_float,
    pub noise_scale_w: c_float,
    pub length_scale: c_float,
    pub dict_dir: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsMatchaModelConfig {
    pub acoustic_model: *const c_char,
    pub vocoder: *const c_char,
    pub lexicon: *const c_char,
    pub tokens: *const c_char,
    pub data_dir: *const c_char,
    pub noise_scale: c_float,
    pub length_scale: c_float,
    pub dict_dir: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsKokoroModelConfig {
    pub model: *const c_char,
    pub voices: *const c_char,
    pub tokens: *const c_char,
    pub data_dir: *const c_char,
    pub length_scale: c_float,
    pub dict_dir: *const c_char,
    pub lexicon: *const c_char,
    pub lang: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsKittenModelConfig {
    pub model: *const c_char,
    pub voices: *const c_char,
    pub tokens: *const c_char,
    pub data_dir: *const c_char,
    pub length_scale: c_float,
    pub lexicon: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsZipvoiceModelConfig {
    pub tokens: *const c_char,
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub vocoder: *const c_char,
    pub data_dir: *const c_char,
    pub lexicon: *const c_char,
    pub feat_scale: c_float,
    pub t_shift: c_float,
    pub target_rms: c_float,
    pub guidance_scale: c_float,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsPocketModelConfig {
    pub lm_flow: *const c_char,
    pub lm_main: *const c_char,
    pub encoder: *const c_char,
    pub decoder: *const c_char,
    pub text_conditioner: *const c_char,
    pub vocab_json: *const c_char,
    pub token_scores_json: *const c_char,
    pub voice_embedding_cache_capacity: i32,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsSupertonicModelConfig {
    pub duration_predictor: *const c_char,
    pub text_encoder: *const c_char,
    pub vector_estimator: *const c_char,
    pub vocoder: *const c_char,
    pub tts_json: *const c_char,
    pub unicode_indexer: *const c_char,
    pub voice_style: *const c_char,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsModelConfig {
    pub vits: SherpaOnnxOfflineTtsVitsModelConfig,
    pub num_threads: i32,
    pub debug: i32,
    pub provider: *const c_char,
    pub matcha: SherpaOnnxOfflineTtsMatchaModelConfig,
    pub kokoro: SherpaOnnxOfflineTtsKokoroModelConfig,
    pub kitten: SherpaOnnxOfflineTtsKittenModelConfig,
    pub zipvoice: SherpaOnnxOfflineTtsZipvoiceModelConfig,
    pub pocket: SherpaOnnxOfflineTtsPocketModelConfig,
    pub supertonic: SherpaOnnxOfflineTtsSupertonicModelConfig,
}

#[repr(C)]
pub struct SherpaOnnxOfflineTtsConfig {
    pub model: SherpaOnnxOfflineTtsModelConfig,
    pub rule_fsts: *const c_char,
    pub max_num_sentences: i32,
    pub rule_fars: *const c_char,
    pub silence_scale: c_float,
}

#[repr(C)]
pub struct SherpaOnnxGeneratedAudio {
    pub samples: *const c_float,
    pub n: i32,
    pub sample_rate: i32,
}

#[repr(C)]
pub struct SherpaOnnxGenerationConfig {
    pub silence_scale: c_float,
    pub speed: c_float,
    pub sid: i32,
    pub reference_audio: *const c_float,
    pub reference_audio_len: i32,
    pub reference_sample_rate: i32,
    pub reference_text: *const c_char,
    pub num_steps: i32,
    pub extra: *const c_char,
    pub phoneme_codepoints: *const i32,
    pub phoneme_codepoints_lens: *const i32,
    pub phoneme_codepoints_num_sentences: i32,
    pub tokens: *const *const c_char,
    pub tokens_lens: *const i32,
    pub tokens_num_sentences: i32,
}

pub type GeneratedAudioProgressCallbackWithArg =
    unsafe extern "C" fn(samples: *const c_float, n: i32, p: c_float, arg: *mut c_void) -> i32;

pub struct Api {
    _lib: Library,
    _ort: Option<Library>,
    pub get_version_str: unsafe extern "C" fn() -> *const c_char,
    pub create_offline_recognizer:
        unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizerConfig) -> *const SherpaOnnxOfflineRecognizer,
    pub destroy_offline_recognizer: unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer),
    pub create_offline_stream:
        unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer) -> *const SherpaOnnxOfflineStream,
    pub destroy_offline_stream: unsafe extern "C" fn(*const SherpaOnnxOfflineStream),
    pub accept_waveform_offline:
        unsafe extern "C" fn(*const SherpaOnnxOfflineStream, i32, *const c_float, i32),
    pub decode_offline_stream:
        unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer, *const SherpaOnnxOfflineStream),
    pub get_offline_stream_result:
        unsafe extern "C" fn(*const SherpaOnnxOfflineStream) -> *const SherpaOnnxOfflineRecognizerResult,
    pub destroy_offline_recognizer_result:
        unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizerResult),
    pub create_vad: unsafe extern "C" fn(
        *const SherpaOnnxVadModelConfig,
        c_float,
    ) -> *const SherpaOnnxVoiceActivityDetector,
    pub destroy_vad: unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector),
    pub vad_accept_waveform:
        unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector, *const c_float, i32),
    pub vad_detected: unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector) -> i32,
    pub vad_clear: unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector),
    pub vad_reset: unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector),
    pub create_offline_tts:
        unsafe extern "C" fn(*const SherpaOnnxOfflineTtsConfig) -> *const SherpaOnnxOfflineTts,
    pub destroy_offline_tts: unsafe extern "C" fn(*const SherpaOnnxOfflineTts),
    pub tts_sample_rate: unsafe extern "C" fn(*const SherpaOnnxOfflineTts) -> i32,
    pub tts_num_speakers: unsafe extern "C" fn(*const SherpaOnnxOfflineTts) -> i32,
    pub tts_generate_with_config: unsafe extern "C" fn(
        *const SherpaOnnxOfflineTts,
        *const c_char,
        *const SherpaOnnxGenerationConfig,
        Option<GeneratedAudioProgressCallbackWithArg>,
        *mut c_void,
    ) -> *const SherpaOnnxGeneratedAudio,
    pub destroy_tts_generated_audio: unsafe extern "C" fn(*const SherpaOnnxGeneratedAudio),
}

// Library 与函数指针在加载后只读，线程安全。
unsafe impl Send for Api {}
unsafe impl Sync for Api {}

impl Api {
    pub unsafe fn load(lib_path: &Path) -> Result<Self, String> {
        #[allow(unused_mut)]
        let mut ort_lib = None;

        #[cfg(target_os = "linux")]
        {
            if let Some(dir) = lib_path.parent() {
                let ort = dir.join("libonnxruntime.so");
                if ort.exists() {
                    if let Ok(l) = libloading::os::unix::Library::open(
                        Some(&ort),
                        libloading::os::unix::RTLD_NOW | libloading::os::unix::RTLD_GLOBAL,
                    ) {
                        ort_lib = Some(Library::from(l));
                    }
                }
            }
        }

        #[cfg(target_os = "windows")]
        let lib = {
            // LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR (0x100) | LOAD_LIBRARY_SEARCH_DEFAULT_DIRS (0x1000)
            const FLAGS: u32 = 0x0000_0100 | 0x0000_1000;
            libloading::os::windows::Library::load_with_flags(lib_path, FLAGS)
                .map(Library::from)
                .map_err(|e| format!("加载动态库失败：{e}"))?
        };

        #[cfg(not(target_os = "windows"))]
        let lib = Library::new(lib_path).map_err(|e| format!("加载动态库失败：{e}"))?;

        macro_rules! sym {
            ($name:literal, $ty:ty) => {{
                let s: libloading::Symbol<$ty> = lib
                    .get($name)
                    .map_err(|e| format!("缺少符号 {}：{e}", String::from_utf8_lossy($name)))?;
                *s
            }};
        }

        let get_version_str = sym!(b"SherpaOnnxGetVersionStr\0", unsafe extern "C" fn() -> *const c_char);
        let create_offline_recognizer = sym!(
            b"SherpaOnnxCreateOfflineRecognizer\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizerConfig) -> *const SherpaOnnxOfflineRecognizer
        );
        let destroy_offline_recognizer = sym!(
            b"SherpaOnnxDestroyOfflineRecognizer\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer)
        );
        let create_offline_stream = sym!(
            b"SherpaOnnxCreateOfflineStream\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer) -> *const SherpaOnnxOfflineStream
        );
        let destroy_offline_stream = sym!(
            b"SherpaOnnxDestroyOfflineStream\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineStream)
        );
        let accept_waveform_offline = sym!(
            b"SherpaOnnxAcceptWaveformOffline\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineStream, i32, *const c_float, i32)
        );
        let decode_offline_stream = sym!(
            b"SherpaOnnxDecodeOfflineStream\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizer, *const SherpaOnnxOfflineStream)
        );
        let get_offline_stream_result = sym!(
            b"SherpaOnnxGetOfflineStreamResult\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineStream) -> *const SherpaOnnxOfflineRecognizerResult
        );
        let destroy_offline_recognizer_result = sym!(
            b"SherpaOnnxDestroyOfflineRecognizerResult\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineRecognizerResult)
        );
        let create_vad = sym!(
            b"SherpaOnnxCreateVoiceActivityDetector\0",
            unsafe extern "C" fn(*const SherpaOnnxVadModelConfig, c_float) -> *const SherpaOnnxVoiceActivityDetector
        );
        let destroy_vad = sym!(
            b"SherpaOnnxDestroyVoiceActivityDetector\0",
            unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector)
        );
        let vad_accept_waveform = sym!(
            b"SherpaOnnxVoiceActivityDetectorAcceptWaveform\0",
            unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector, *const c_float, i32)
        );
        let vad_detected = sym!(
            b"SherpaOnnxVoiceActivityDetectorDetected\0",
            unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector) -> i32
        );
        let vad_clear = sym!(
            b"SherpaOnnxVoiceActivityDetectorClear\0",
            unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector)
        );
        let vad_reset = sym!(
            b"SherpaOnnxVoiceActivityDetectorReset\0",
            unsafe extern "C" fn(*const SherpaOnnxVoiceActivityDetector)
        );
        let create_offline_tts = sym!(
            b"SherpaOnnxCreateOfflineTts\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineTtsConfig) -> *const SherpaOnnxOfflineTts
        );
        let destroy_offline_tts = sym!(
            b"SherpaOnnxDestroyOfflineTts\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineTts)
        );
        let tts_sample_rate = sym!(
            b"SherpaOnnxOfflineTtsSampleRate\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineTts) -> i32
        );
        let tts_num_speakers = sym!(
            b"SherpaOnnxOfflineTtsNumSpeakers\0",
            unsafe extern "C" fn(*const SherpaOnnxOfflineTts) -> i32
        );
        let tts_generate_with_config = sym!(
            b"SherpaOnnxOfflineTtsGenerateWithConfig\0",
            unsafe extern "C" fn(
                *const SherpaOnnxOfflineTts,
                *const c_char,
                *const SherpaOnnxGenerationConfig,
                Option<GeneratedAudioProgressCallbackWithArg>,
                *mut c_void,
            ) -> *const SherpaOnnxGeneratedAudio
        );
        let destroy_tts_generated_audio = sym!(
            b"SherpaOnnxDestroyOfflineTtsGeneratedAudio\0",
            unsafe extern "C" fn(*const SherpaOnnxGeneratedAudio)
        );

        Ok(Self {
            _lib: lib,
            _ort: ort_lib,
            get_version_str,
            create_offline_recognizer,
            destroy_offline_recognizer,
            create_offline_stream,
            destroy_offline_stream,
            accept_waveform_offline,
            decode_offline_stream,
            get_offline_stream_result,
            destroy_offline_recognizer_result,
            create_vad,
            destroy_vad,
            vad_accept_waveform,
            vad_detected,
            vad_clear,
            vad_reset,
            create_offline_tts,
            destroy_offline_tts,
            tts_sample_rate,
            tts_num_speakers,
            tts_generate_with_config,
            destroy_tts_generated_audio,
        })
    }
}

pub fn zero_offline_recognizer_config() -> SherpaOnnxOfflineRecognizerConfig {
    unsafe { std::mem::zeroed() }
}

pub fn zero_vad_config() -> SherpaOnnxVadModelConfig {
    unsafe { std::mem::zeroed() }
}

pub fn zero_tts_config() -> SherpaOnnxOfflineTtsConfig {
    unsafe { std::mem::zeroed() }
}

pub fn zero_generation_config() -> SherpaOnnxGenerationConfig {
    unsafe { std::mem::zeroed() }
}

pub fn c_str_ptr(s: &Option<std::ffi::CString>) -> *const c_char {
    s.as_ref().map(|v| v.as_ptr()).unwrap_or(ptr::null())
}

pub fn _unused_c_int(_: c_int) {}
