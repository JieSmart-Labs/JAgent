import AVFoundation
import CoreAudio
import Foundation
import Speech

// asr 在 macOS 上的实现：AVAudioEngine 采集麦克风，Apple 的
// SFSpeechRecognizer 在本机识别。音频始终留在进程内，不上传。

/// runByOtherApp 报告本进程是否被别的应用当责任方启动。从终端或 IDE 直接
/// 运行 app 包里的可执行文件时，TCC 认定责任方是那个终端（`__CFBundleIdentifier`
/// 指向它，而不是本 app），于是按「没有用途说明」直接结束进程。这不是
/// 权限被拒，换一种启动方式就能用，所以单独报一个可操作的错误。
func runByOtherApp() -> String? {
    let own = Bundle.main.bundleIdentifier ?? ""
    let responsible = ProcessInfo.processInfo.environment["__CFBundleIdentifier"] ?? ""
    if !responsible.isEmpty && !own.isEmpty && responsible != own {
        return responsible
    }
    return nil
}

func makeRecognizer() throws -> any Recognizer {
    // 没有语音识别框架的机器上 SFSpeechRecognizer 为 nil。
    guard SFSpeechRecognizer() != nil else { throw NativeError.unsupported }
    return AppleRecognizer()
}

/// AppleRecognizer 是 asr.Recognizer 的 macOS 实现。
final class AppleRecognizer: Recognizer {
    /// 正在进行的识别；Stop 用它结束录音并取回已识别的文本。
    private let lock = NSLock()
    private var active: RecognizerSession?

    func devices() throws -> [Device] {
        InputDevices.list()
    }

    func status(locale: String) async throws -> Status {
        let id = locale.isEmpty ? Locale.current.identifier : locale
        guard let recognizer = SFSpeechRecognizer(locale: Locale(identifier: id)) else {
            return Status(
                engine: .engineApple, locale: id, ready: false, remote: false,
                message: "系统没有「\(id)」的语音识别，请换一种语言。"
            )
        }
        guard recognizer.isAvailable else {
            return Status(
                engine: .engineApple, locale: id, ready: false, remote: false,
                message: "「\(id)」的语音识别暂时不可用，稍后再试。"
            )
        }
        // 只有能本机识别的语言才免于上传；其余交给调用方在选中时征得同意。
        return Status(
            engine: .engineApple, locale: id, ready: true,
            remote: !recognizer.supportsOnDeviceRecognition,
            message: ""
        )
    }

    func transcribe(opts: Options, onPartial: @escaping @Sendable (String) -> Void) async throws -> Result {
        if runByOtherApp() != nil {
            throw AsrError.notStandalone
        }
        try await Permissions.ensure()
        let id = opts.locale.isEmpty ? Locale.current.identifier : opts.locale
        guard let recognizer = SFSpeechRecognizer(locale: Locale(identifier: id)) else {
            throw AsrError.locale
        }
        guard recognizer.isAvailable else { throw AsrError.locale }
        let session = RecognizerSession(recognizer: recognizer, locale: id, opts: opts, onPartial: onPartial)
        lock.lock()
        active = session
        lock.unlock()
        defer {
            lock.lock()
            if active === session { active = nil }
            lock.unlock()
        }
        return try await session.run()
    }

    /// stop 结束当前这次识别；没有识别在进行时什么也不做。
    func stop() throws {
        lock.lock()
        let session = active
        lock.unlock()
        session?.requestStop()
    }
}

/// Permissions 汇总一次识别需要的两项系统授权：麦克风与语音识别。
///
/// 两项授权请求都必须从主线程发起：AVFoundation 与 Speech 在后台线程调用
/// requestAccess 会直接 abort（SIGABRT，无异常信息）。Go 侧调 Transcribe 的
/// goroutine 不是主线程，所以这里把请求派发到主队列，并等回执。
enum Permissions {
    static func ensure() async throws {
        guard await microphoneGranted() else { throw AsrError.permission }
        guard await speechGranted() else { throw AsrError.permission }
    }

    private static func microphoneGranted() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized:
            return true
        case .notDetermined:
            return await ask { resume in
                AVCaptureDevice.requestAccess(for: .audio) { resume($0) }
            }
        default:
            return false
        }
    }

    private static func speechGranted() async -> Bool {
        switch SFSpeechRecognizer.authorizationStatus() {
        case .authorized:
            return true
        case .notDetermined:
            return await ask { resume in
                SFSpeechRecognizer.requestAuthorization { status in
                    resume(status == .authorized)
                }
            }
        default:
            return false
        }
    }

    /// ask 在主队列上发起一次授权请求，完成后回到调用方。系统只弹一次框；
    /// 用户已经在系统设置里决定过的状态由前面的 status 分支处理。
    private static func ask(_ request: @escaping (@escaping (Bool) -> Void) -> Void) async -> Bool {
        await withCheckedContinuation { cont in
            let resumed = ResumeOnce(cont)
            DispatchQueue.main.async {
                request { ok in
                    resumed.finish(ok)
                }
            }
        }
    }
}

/// ResumeOnce 保证一次 continuation 只被恢复一次：系统偶尔会连调两次回调，
/// 重复 resume 会让运行时直接终止进程。
private final class ResumeOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var cont: CheckedContinuation<Bool, Never>?

    init(_ cont: CheckedContinuation<Bool, Never>) { self.cont = cont }

    func finish(_ ok: Bool) {
        lock.lock()
        let cont = self.cont
        self.cont = nil
        lock.unlock()
        cont?.resume(returning: ok)
    }
}

/// InputDevices 用 CoreAudio 列出有输入通道的设备，默认输入排在最前。
enum InputDevices {
    static func list() -> [Device] {
        let fallback = defaultInputID()
        var ids = inputDeviceIDs()
        if let fallback, let i = ids.firstIndex(of: fallback) {
            ids.remove(at: i)
            ids.insert(fallback, at: 0)
        }
        return ids.map { id in
            Device(id: String(id), name: name(of: id) ?? "音频输入")
        }
    }

    private static func inputDeviceIDs() -> [AudioDeviceID] {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDevices,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )
        var size: UInt32 = 0
        let system = AudioObjectID(kAudioObjectSystemObject)
        guard AudioObjectGetPropertyDataSize(system, &address, 0, nil, &size) == noErr,
              size > 0 else { return [] }
        var ids = [AudioDeviceID](repeating: 0, count: Int(size) / MemoryLayout<AudioDeviceID>.size)
        guard AudioObjectGetPropertyData(system, &address, 0, nil, &size, &ids) == noErr else {
            return []
        }
        return ids.filter { inputChannels(of: $0) > 0 }
    }

    private static func defaultInputID() -> AudioDeviceID? {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultInputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )
        var id = AudioDeviceID(0)
        var size = UInt32(MemoryLayout<AudioDeviceID>.size)
        let system = AudioObjectID(kAudioObjectSystemObject)
        guard AudioObjectGetPropertyData(system, &address, 0, nil, &size, &id) == noErr else {
            return nil
        }
        return id == 0 ? nil : id
    }

    /// inputChannels 读设备在输入方向上的通道总数；0 表示只有输出。
    private static func inputChannels(of id: AudioDeviceID) -> Int {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioDevicePropertyStreamConfiguration,
            mScope: kAudioDevicePropertyScopeInput,
            mElement: kAudioObjectPropertyElementMain
        )
        var size: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(id, &address, 0, nil, &size) == noErr,
              size > 0 else { return 0 }
        let raw = UnsafeMutableRawPointer.allocate(
            byteCount: Int(size), alignment: MemoryLayout<AudioBufferList>.alignment
        )
        defer { raw.deallocate() }
        let list = raw.assumingMemoryBound(to: AudioBufferList.self)
        guard AudioObjectGetPropertyData(id, &address, 0, nil, &size, list) == noErr else {
            return 0
        }
        return UnsafeMutableAudioBufferListPointer(list).reduce(0) { $0 + Int($1.mNumberChannels) }
    }

    private static func name(of id: AudioDeviceID) -> String? {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioObjectPropertyName,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )
        var size = UInt32(MemoryLayout<CFString?>.size)
        var value: CFString?
        guard AudioObjectGetPropertyData(id, &address, 0, nil, &size, &value) == noErr else {
            return nil
        }
        return value as String?
    }
}

/// RecognizerSession 跑一次「录音 + 识别」，把 AVAudioEngine 的回调桥成一次
/// async 调用。取消（Go 侧 ctx 结束）走正常收尾，返回已识别的文本。
final class RecognizerSession: @unchecked Sendable {
    /// 最长一次录音，超过后自动结束，避免忘记停止时一直占着麦克风。
    private static let maxDuration: TimeInterval = 120
    /// 结束时等待识别器吐出最后一个结果的时间。
    private static let settleDelay: TimeInterval = 0.9

    private let recognizer: SFSpeechRecognizer
    private let locale: String
    private let opts: Options
    private let onPartial: @Sendable (String) -> Void
    private let lock = NSLock()

    private var engine: AVAudioEngine?
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?
    private var continuation: CheckedContinuation<Result, Error>?
    private var text = ""
    private var startedAt = Date()
    private var stopping = false
    private var watchdog: DispatchWorkItem?

    init(recognizer: SFSpeechRecognizer, locale: String, opts: Options,
         onPartial: @escaping @Sendable (String) -> Void) {
        self.recognizer = recognizer
        self.locale = locale
        self.opts = opts
        self.onPartial = onPartial
    }

    func run() async throws -> Result {
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { cont in
                lock.lock()
                continuation = cont
                lock.unlock()
                start()
            }
        } onCancel: {
            // ctx 被取消说明调用方要放弃这次识别，按正常路径收尾即可。
            self.requestStop()
        }
    }

    /// requestStop 让这次识别结束录音并交回已识别的文本，可从任意线程调用。
    func requestStop() {
        stop()
    }

    /// start 装好引擎与识别请求并开始采集。
    private func start() {
        let engine = AVAudioEngine()
        let input = engine.inputNode
        if opts.echoCancellation {
            // 语音通话必须开：扬声器在放模型的回答，不消除回声就会把自己
            // 的话当成用户在抢话。设备或系统不给时只少一层处理，不影响
            // 识别——通话另有打断的字数与时长的门槛兜底。
            do {
                try input.setVoiceProcessingEnabled(true)
            } catch {
                // 故意不向上抛：语音识别本身仍然可用。
            }
        }
        selectInput(input, id: opts.deviceID)

        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else {
            settleFailure(AsrError.noDevice)
            return
        }

        let request = SFSpeechAudioBufferRecognitionRequest()
        request.shouldReportPartialResults = true
        request.taskHint = .dictation
        if !opts.hints.isEmpty {
            request.contextualStrings = Array(opts.hints.prefix(100))
        }
        if recognizer.supportsOnDeviceRecognition {
            // 只在本机识别，音频不离开这台机器。
            request.requiresOnDeviceRecognition = true
        }
        let task = recognizer.recognitionTask(with: request) { [weak self] result, error in
            self?.handle(result: result, error: error)
        }

        lock.lock()
        self.engine = engine
        self.request = request
        self.task = task
        self.startedAt = Date()
        lock.unlock()
        input.installTap(onBus: 0, bufferSize: 4096, format: format) { buffer, _ in
            request.append(buffer)
        }
        engine.prepare()
        do {
            try engine.start()
        } catch {
            settleFailure(error)
            return
        }

        let watchdog = DispatchWorkItem { [weak self] in self?.stop() }
        lock.lock()
        self.watchdog = watchdog
        lock.unlock()
        DispatchQueue.global().asyncAfter(deadline: .now() + Self.maxDuration, execute: watchdog)
    }

    /// selectInput 把引擎的输入单元指到用户挑的设备。空 ID、非法 ID 或设备
    /// 已拔掉时保持系统默认输入，不让整次识别失败。
    private func selectInput(_ input: AVAudioInputNode, id: String) {
        guard !id.isEmpty, let number = UInt32(id), let unit = input.audioUnit else { return }
        var device = AudioDeviceID(number)
        _ = AudioUnitSetProperty(
            unit,
            kAudioOutputUnitProperty_CurrentDevice,
            kAudioUnitScope_Global,
            0,
            &device,
            UInt32(MemoryLayout<AudioDeviceID>.size)
        )
    }

    /// handle 收识别器的部分与最终结果。每次都用完整的最佳转写覆盖，避免
    /// 倒装重复。
    private func handle(result: SFSpeechRecognitionResult?, error: Error?) {
        if let result {
            let partial = result.bestTranscription.formattedString
            lock.lock()
            text = partial
            lock.unlock()
            // 中间结果交给调用方：语音通话靠它判断说完没有。空串不回调，
            // 免得调用方把「还没听清」当成「用户开始说话」。
            if !partial.isEmpty {
                onPartial(partial)
            }
            if result.isFinal {
                stop()
                return
            }
        }
        if error != nil {
            stop()
        }
    }

    /// stop 结束采集与识别；识别器在 endAudio 之后还会回调一次 final，等它
    /// 一小段时间再收尾。重复调用只生效一次。
    private func stop() {
        lock.lock()
        if stopping {
            lock.unlock()
            return
        }
        stopping = true
        let watchdog = self.watchdog
        self.watchdog = nil
        let engine = self.engine
        let request = self.request
        let task = self.task
        lock.unlock()

        watchdog?.cancel()
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        request?.endAudio()

        DispatchQueue.global().asyncAfter(deadline: .now() + Self.settleDelay) { [weak self] in
            guard let self else { return }
            task?.cancel()
            self.settleSuccess()
        }
    }

    /// settleSuccess 用当前文本收尾。
    private func settleSuccess() {
        lock.lock()
        let cont = continuation
        continuation = nil
        let text = self.text.trimmingCharacters(in: .whitespacesAndNewlines)
        let elapsed = Date().timeIntervalSince(startedAt)
        lock.unlock()
        guard let cont else { return }
        cont.resume(returning: Result(
            text: text,
            locale: locale,
            engine: .engineApple,
            durationMs: Int64((elapsed * 1000).rounded())
        ))
    }

    /// settleFailure 立刻以错误收尾；已经开始收尾时忽略。
    private func settleFailure(_ error: Error) {
        lock.lock()
        let cont = continuation
        continuation = nil
        let engine = self.engine
        lock.unlock()
        engine?.stop()
        guard let cont else { return }
        cont.resume(throwing: error)
    }
}
