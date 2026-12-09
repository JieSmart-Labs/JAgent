//! asr 的 Rust 实现，只在 Windows 上有内容：WinRT 的 SpeechRecognizer 用
//! 系统语音包在本机识别。其他平台由 swift/ 实现，这里的构造函数返回
//! unsupported，让 `mygo native check` 在本机能编译。

mod mygo;

use mygo::*;
use std::sync::Arc;

#[cfg(windows)]
mod winrt;

pub fn make_recognizer() -> Result<Arc<dyn Recognizer>, Error> {
    #[cfg(windows)]
    {
        return Ok(Arc::new(winrt::WinRTRecognizer::new()));
    }
    #[cfg(not(windows))]
    {
        Err(Error::Unsupported)
    }
}
