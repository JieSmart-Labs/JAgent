//! WinRT 实现：用系统自带的 SpeechRecognizer 录音并识别，全部在本机完成。

use super::mygo::*;
use std::sync::Arc;
use windows::core::{HSTRING, init_mta};
use windows::Foundation::TypedEventHandler;
use windows::Globalization::Language;
use windows::Media::SpeechRecognition::{
    SpeechContinuousRecognitionMode, SpeechContinuousRecognitionResultGeneratedEventArgs,
    SpeechContinuousRecognitionSession, SpeechRecognitionCompilationResult,
    SpeechRecognitionResultStatus, SpeechRecognizer,
};

/// WinRTRecognizer 是 asr.Recognizer 的 Windows 实现。每次识别新建一个
/// SpeechRecognizer，用完即关，不让 COM 对象长期占着麦克风。
pub struct WinRTRecognizer {
    /// 正在进行的识别会话；Stop 用它结束录音并取回已识别的文本。
    active: std::sync::Mutex<Option<Arc<SessionState>>>,
}

impl Default for WinRTRecognizer {
    fn default() -> Self {
        Self { active: std::sync::Mutex::new(None) }
    }
}

impl WinRTRecognizer {
    pub fn new() -> Self {
        Self::default()
    }
}

impl Recognizer for WinRTRecognizer {
    fn devices(&self) -> Result<Vec<Device>, Error> {
        com()?;
        // WinRT 只能录系统默认输入，列成一项，与真实能力一致。
        Ok(vec![Device {
            id: String::new(),
            name: "系统默认麦克风".to_string(),
        }])
    }

    fn stop(&self) -> Result<(), Error> {
        if let Some(state) = self.active.lock().unwrap().as_ref() {
            state.request_stop();
        }
        Ok(())
    }

    fn status(&self, _ctx: &Context, locale: String) -> Result<Status, Error> {
        com()?;
        let tag = language_tag(&locale);
        let Ok(recognizer) = recognizer_for(&tag) else {
            return Ok(Status {
                engine: Engine::EngineWinRT,
                locale: tag.clone(),
                ready: false,
                remote: false,
                message: format!(
                    "系统没有「{}」的语音识别。请在 设置 › 时间和语言 › 语音 中安装对应语言包。",
                    tag
                ),
            });
        };
        let ready = compile_ok(&recognizer).unwrap_or(false);
        recognizer.Close().ok();
        Ok(Status {
            engine: Engine::EngineWinRT,
            locale: tag.clone(),
            ready,
            // WinRT 的离线识别只认已安装的语音包，装了就在本机跑。
            remote: false,
            message: if ready {
                String::new()
            } else {
                format!(
                    "「{}」的语音包不可用，请在 设置 › 时间和语言 › 语音 中安装。",
                    tag
                )
            },
        })
    }

    fn transcribe(
        &self,
        ctx: &Context,
        opts: Options,
        on_partial: std::sync::Arc<dyn Fn(String) + Send + Sync>,
    ) -> Result<Result, Error> {
        com()?;
        let locale = language_tag(&opts.locale);
        let recognizer = recognizer_for(&locale).map_err(|_| Error::from(AsrError::Locale))?;
        if !compile_ok(&recognizer)? {
            recognizer.Close().ok();
            return Err(AsrError::Locale.into());
        }

        let session = recognizer
            .ContinuousRecognitionSession()
            .map_err(|e| winrt_error("打开连续识别会话", e))?;

        let sink = Arc::new(SessionState::default());
        *self.active.lock().unwrap() = Some(sink.clone());
        let writer = sink.clone();
        let partial = on_partial.clone();
        let handler = TypedEventHandler::<
            SpeechContinuousRecognitionSession,
            SpeechContinuousRecognitionResultGeneratedEventArgs,
        >::new(move |_sender, args| {
            if let Some(args) = args.as_ref() {
                if let Ok(result) = args.Result() {
                    if let Ok(text) = result.Text() {
                        writer.append_text(text.to_string_lossy());
                        // 连续识别的每条结果都是增量片段，拼起来才是「到目前为止」
                        // 的全文；语音通话按它判断说完没有。
                        let full = writer.text();
                        if !full.trim().is_empty() {
                            partial(full);
                        }
                    }
                }
            }
            Ok(())
        });
        let token = session
            .ResultGenerated(&handler)
            .map_err(|e| winrt_error("订阅识别结果", e))?;

        let started = std::time::Instant::now();
        let begin = section(session.StartWithModeAsync(SpeechContinuousRecognitionMode::Default));
        let Some(start) = begin else {
            session.RemoveResultGenerated(token).ok();
            recognizer.Close().ok();
            return Err(AsrError::NoDevice.into());
        };
        if start.join().is_err() {
            session.RemoveResultGenerated(token).ok();
            recognizer.Close().ok();
            return Err(AsrError::NoDevice.into());
        }

        // 录音持续到 Stop 被调用、ctx 被取消或系统侧结束；短轮询让两者都
        // 及时生效。
        let mut stopped = false;
        while started.elapsed() < std::time::Duration::from_secs(120) {
            if sink.stop_requested() {
                stopped = true;
                break;
            }
            if ctx.is_canceled() {
                break;
            }
            match ctx.sleep(std::time::Duration::from_millis(120)) {
                Ok(()) => {}
                Err(Error::Canceled) => break,
                Err(_) => break,
            }
        }

        // StopAsync 让最后一段语音走完识别回调；CancelAsync 会把它丢掉。
        if let Ok(stop) = session.StopAsync() {
            let _ = stop.join();
        }
        session.RemoveResultGenerated(token).ok();
        *self.active.lock().unwrap() = None;
        let text = sink.text();
        let status = sink.status();
        recognizer.Close().ok();

        if text.is_empty() {
            if status == Some(SpeechRecognitionResultStatus::MicrophoneUnavailable) {
                return Err(AsrError::NoDevice.into());
            }
            if stopped {
                // 点了停止但没说话：空结果，让上层给「没有听清」提示。
                return Err(AsrError::NoSpeech.into());
            }
        }
        Ok(Result {
            text: text.trim().to_string(),
            locale,
            engine: Engine::EngineWinRT,
            duration_ms: started.elapsed().as_millis() as i64,
        })
    }
}

/// SessionState 收集识别回调给出的文本与最后一次结果状态。
#[derive(Default)]
struct SessionState {
    inner: std::sync::Mutex<SessionInner>,
}

#[derive(Default)]
struct SessionInner {
    text: String,
    status: Option<SpeechRecognitionResultStatus>,
    stop: bool,
}

impl SessionState {
    /// append_text 把一条识别结果拼到已识别文本后面。WinRT 的连续识别
    /// 每段只给新说的那部分，不像 Apple 每次给全文。
    fn append_text(&self, text: String) {
        let mut inner = self.inner.lock().unwrap();
        inner.status = Some(SpeechRecognitionResultStatus::Success);
        let piece = text.trim();
        if piece.is_empty() {
            return;
        }
        if !inner.text.is_empty() && !inner.text.ends_with(' ') {
            inner.text.push(' ');
        }
        inner.text.push_str(piece);
    }

    fn text(&self) -> String {
        self.inner.lock().unwrap().text.clone()
    }

    fn status(&self) -> Option<SpeechRecognitionResultStatus> {
        self.inner.lock().unwrap().status
    }

    /// request_stop 让 transcribe 的轮询退出，可从任意线程调用。
    fn request_stop(&self) {
        self.inner.lock().unwrap().stop = true;
    }

    fn stop_requested(&self) -> bool {
        self.inner.lock().unwrap().stop
    }
}

/// com 初始化当前线程的多线程套间；WinRT 调用需要它，进程内重复调用安全。
fn com() -> Result<(), Error> {
    init_mta().map_err(|e| Error::other(format!("COM 初始化失败：{}", e)))
}

/// recognizer_for 用语言标记建识别器；失败表示系统没有这个语言的语音包。
fn recognizer_for(tag: &str) -> windows::core::Result<SpeechRecognizer> {
    let language = Language::CreateLanguage(&HSTRING::from(tag))?;
    SpeechRecognizer::Create(&language)
}

/// compile_ok 编译默认约束，确认这套语音包真的能用。
fn compile_ok(recognizer: &SpeechRecognizer) -> Result<bool, Error> {
    let result: SpeechRecognitionCompilationResult = recognizer
        .CompileConstraintsAsync()
        .map_err(|e| winrt_error("编译识别约束", e))?
        .join()
        .map_err(|e| winrt_error("编译识别约束", e))?;
    let status = result
        .Status()
        .map_err(|e| winrt_error("读取编译结果", e))?;
    Ok(status == SpeechRecognitionResultStatus::Success)
}

/// language_tag 把空语言标记换成系统语音语言，其余原样返回。
fn language_tag(locale: &str) -> String {
    if !locale.is_empty() {
        return locale.to_string();
    }
    SpeechRecognizer::SystemSpeechLanguage()
        .and_then(|l| l.LanguageTag())
        .map(|t| t.to_string_lossy())
        .unwrap_or_else(|_| "en-US".to_string())
}

/// section 把 WinRT 的启动结果折成「成功拿到的值」与「失败」，失败由调用方
/// 翻译成可操作的中文提示。
fn section<T>(result: windows::core::Result<T>) -> Option<T> {
    result.ok()
}

/// winrt_error 把 WinRT 的 HRESULT 错误包成带步骤说明的错误。
fn winrt_error(step: &str, err: windows::core::Error) -> Error {
    Error::other(format!("{}失败：{}", step, err))
}
