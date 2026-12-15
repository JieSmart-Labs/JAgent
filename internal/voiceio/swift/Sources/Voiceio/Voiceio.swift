import AVFoundation
import CoreAudio
import Foundation

// voiceio 的 macOS 实现：单一 AVAudioEngine 同步管理采集、播放与系统级
// VoiceProcessingIO 回声消除。高频采集经 CaptureRing 由独立 Go 协程通过
// ReadCapture(*native.Buffer) 零拷贝同步拉取，不触碰 UI 主线程。

func runByOtherApp() -> String? {
    let own = Bundle.main.bundleIdentifier ?? ""
    let responsible = ProcessInfo.processInfo.environment["__CFBundleIdentifier"] ?? ""
    if !responsible.isEmpty && !own.isEmpty && responsible != own {
        return responsible
    }
    return nil
}

func makeEngine() -> any Engine {
    AppleVoiceEngine()
}

final class AppleVoiceEngine: Engine, @unchecked Sendable {
    func `open`(opts: StreamOptions, onPlayback: @escaping @Sendable (PlaybackEvent) -> Void) async throws -> any Session {
        if opts.enableCapture {
            if runByOtherApp() != nil {
                throw VoiceioError.notStandalone
            }
            guard await MicPermission.ensure() else {
                throw VoiceioError.permission
            }
        }
        return try AppleVoiceSession(opts: opts, onPlayback: onPlayback)
    }
}

/// MicPermission 在主线程发起麦克风授权请求，避免 AVFoundation 在后台线程 abort。
enum MicPermission {
    static func ensure() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized:
            return true
        case .notDetermined:
            return await withCheckedContinuation { cont in
                let once = ResumeOnce(cont)
                DispatchQueue.main.async {
                    AVCaptureDevice.requestAccess(for: .audio) { ok in
                        once.finish(ok)
                    }
                }
            }
        default:
            return false
        }
    }
}

private final class ResumeOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var cont: CheckedContinuation<Bool, Never>?
    init(_ cont: CheckedContinuation<Bool, Never>) { self.cont = cont }
    func finish(_ ok: Bool) {
        lock.lock()
        let c = cont
        cont = nil
        lock.unlock()
        c?.resume(returning: ok)
    }
}

/// CaptureRing 是连接 CoreAudio 实时回调与 Go ReadCapture 阻塞读取的有界环形字节缓冲。
/// 满时丢弃最旧字节，绝不阻塞实时音频线程；close() 立刻唤醒等待中的读取方。
final class CaptureRing: @unchecked Sendable {
    private let cond = NSCondition()
    private var buf: [UInt8]
    private var head = 0
    private var count = 0
    private var closed = false
    private let capacity: Int

    init(capacity: Int) {
        self.capacity = max(4096, capacity)
        self.buf = [UInt8](repeating: 0, count: self.capacity)
    }

    func push(_ data: UnsafeBufferPointer<UInt8>) {
        guard !data.isEmpty else { return }
        cond.lock()
        defer { cond.unlock() }
        if closed { return }
        let n = data.count
        if n >= capacity {
            let start = n - capacity
            for i in 0..<capacity {
                buf[i] = data[start + i]
            }
            head = 0
            count = capacity
            cond.signal()
            return
        }
        let overflow = (count + n) - capacity
        if overflow > 0 {
            head = (head + overflow) % capacity
            count -= overflow
        }
        var tail = (head + count) % capacity
        for i in 0..<n {
            buf[tail] = data[i]
            tail += 1
            if tail == capacity { tail = 0 }
        }
        count += n
        cond.signal()
    }

    func read(into dst: UnsafeMutableRawBufferPointer, wantBytes: Int) throws -> Int {
        let target = min(wantBytes, dst.count)
        guard target > 0 else { return 0 }
        cond.lock()
        defer { cond.unlock() }
        while count < target && !closed {
            cond.wait()
        }
        if closed {
            throw VoiceioError.closed
        }
        let out = dst.bindMemory(to: UInt8.self)
        var idx = head
        for i in 0..<target {
            out[i] = buf[idx]
            idx += 1
            if idx == capacity { idx = 0 }
        }
        head = idx
        count -= target
        return target
    }

    func close() {
        cond.lock()
        closed = true
        cond.broadcast()
        cond.unlock()
    }
}

/// AppleVoiceSession 持有一条完整的双工或纯播放 AVAudioEngine 会话。
final class AppleVoiceSession: Session, @unchecked Sendable {
    private static let playbackRate: Double = 24000

    private let lock = NSLock()
    private let opts: StreamOptions
    private let captureRate: Int
    private let frameBytes: Int
    private let ring: CaptureRing

    private var engine: AVAudioEngine?
    private var playerNode: AVAudioPlayerNode?
    private var playFormat: AVAudioFormat?
    private var caps: Capabilities
    private var onPlayback: (@Sendable (PlaybackEvent) -> Void)?

    private var generation: UInt64 = 1
    private var startedKeys = Set<UInt64>()
    private var closed = false

    init(opts: StreamOptions, onPlayback: @escaping @Sendable (PlaybackEvent) -> Void) throws {
        self.opts = opts
        self.captureRate = opts.captureRate > 0 ? opts.captureRate : 16000
        let frameSamples = opts.frameSamples > 0 ? opts.frameSamples : 512
        self.frameBytes = frameSamples * 2
        // 环形缓冲保留约 2 秒 16kHz 16-bit 音频。
        self.ring = CaptureRing(capacity: self.captureRate * 2 * 2)
        self.onPlayback = onPlayback
        self.caps = Capabilities(aecActive: false, sampleRate: self.captureRate, degradeNote: "")

        let wantVPIO = opts.enableCapture && opts.enablePlayback && opts.enableAEC
        if wantVPIO {
            do {
                try startEngine(useVPIO: true)
                self.caps = Capabilities(aecActive: true, sampleRate: self.captureRate, degradeNote: "")
                return
            } catch {
                // 外接声卡或蓝牙设备可能导致 VPIO 聚合设备创建失败：自动降级重试无 VPIO，
                // 向上报告 AECActive=false 让判停器收紧打断门槛。
                teardownEngine()
                try startEngine(useVPIO: false)
                self.caps = Capabilities(
                    aecActive: false,
                    sampleRate: self.captureRate,
                    degradeNote: "当前音频设备不支持系统回声消除，已启用防自激保护"
                )
                return
            }
        }
        try startEngine(useVPIO: false)
    }

    private func startEngine(useVPIO: Bool) throws {
        let engine = AVAudioEngine()
        var player: AVAudioPlayerNode?
        var outFmt: AVAudioFormat?

        if opts.enableCapture {
            let input = engine.inputNode
            if useVPIO {
                try input.setVoiceProcessingEnabled(true)
            } else {
                selectInputDevice(input, id: opts.inputDeviceID)
            }
            let hwFormat = input.outputFormat(forBus: 0)
            guard hwFormat.sampleRate > 0, hwFormat.channelCount > 0 else {
                throw VoiceioError.noDevice
            }
            guard let targetFmt = AVAudioFormat(
                commonFormat: .pcmFormatInt16,
                sampleRate: Double(captureRate),
                channels: 1,
                interleaved: true
            ), let converter = AVAudioConverter(from: hwFormat, to: targetFmt) else {
                throw VoiceioError.noDevice
            }
            let ring = self.ring
            let ratio = Double(captureRate) / hwFormat.sampleRate
            input.installTap(onBus: 0, bufferSize: 1024, format: hwFormat) { buffer, _ in
                let capFrames = AVAudioFrameCount(max(64, Int(ceil(Double(buffer.frameLength) * ratio)) + 16))
                guard let converted = AVAudioPCMBuffer(pcmFormat: targetFmt, frameCapacity: capFrames) else {
                    return
                }
                var fed = false
                var err: NSError?
                let status = converter.convert(to: converted, error: &err) { _, outStatus in
                    if fed {
                        outStatus.pointee = .noDataNow
                        return nil
                    }
                    fed = true
                    outStatus.pointee = .haveData
                    return buffer
                }
                if status == .error || converted.frameLength == 0 { return }
                guard let chData = converted.int16ChannelData else { return }
                let byteCount = Int(converted.frameLength) * MemoryLayout<Int16>.size
                chData[0].withMemoryRebound(to: UInt8.self, capacity: byteCount) { ptr in
                    ring.push(UnsafeBufferPointer(start: ptr, count: byteCount))
                }
            }
        }

        if opts.enablePlayback {
            let node = AVAudioPlayerNode()
            guard let fmt = AVAudioFormat(
                commonFormat: .pcmFormatFloat32,
                sampleRate: Self.playbackRate,
                channels: 1,
                interleaved: false
            ) else {
                throw VoiceioError.noDevice
            }
            engine.attach(node)
            engine.connect(node, to: engine.mainMixerNode, format: fmt)
            player = node
            outFmt = fmt
        }

        engine.prepare()
        try engine.start()
        player?.play()

        self.engine = engine
        self.playerNode = player
        self.playFormat = outFmt
    }

    private func teardownEngine() {
        playerNode?.stop()
        if opts.enableCapture {
            engine?.inputNode.removeTap(onBus: 0)
        }
        engine?.stop()
        engine = nil
        playerNode = nil
        playFormat = nil
    }

    private func selectInputDevice(_ input: AVAudioInputNode, id: String) {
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

    func capabilities() -> Capabilities {
        lock.lock()
        defer { lock.unlock() }
        return caps
    }

    func readCapture(buf: NativeBuffer) throws -> Int {
        if !opts.enableCapture {
            throw VoiceioError.closed
        }
        return try ring.read(into: buf.bytes, wantBytes: frameBytes)
    }

    func enqueuePCM(
        generation gen: UInt64,
        utteranceID: UInt64,
        sentenceIdx: Int,
        sampleRate: Int,
        pcm16: Data,
        finalChunk: Bool
    ) throws {
        lock.lock()
        if closed {
            lock.unlock()
            throw VoiceioError.closed
        }
        if gen != self.generation || !opts.enablePlayback {
            lock.unlock()
            return
        }
        guard let player = self.playerNode, let fmt = self.playFormat else {
            lock.unlock()
            return
        }
        let key = (utteranceID << 20) ^ UInt64(max(0, sentenceIdx))
        let isFirst = !startedKeys.contains(key)
        if isFirst {
            startedKeys.insert(key)
        }
        let cb = self.onPlayback
        lock.unlock()

        if isFirst {
            cb?(PlaybackEvent(generation: gen, utteranceID: utteranceID, sentenceIdx: sentenceIdx, kind: "started"))
        }

        let inRate = sampleRate > 0 ? sampleRate : Int(Self.playbackRate)
        guard let pcmBuf = makeResampledBuffer(pcm16: pcm16, inRate: inRate, targetFmt: fmt) else {
            if finalChunk {
                cb?(PlaybackEvent(generation: gen, utteranceID: utteranceID, sentenceIdx: sentenceIdx, kind: "finished"))
            }
            return
        }

        if !player.isPlaying {
            player.play()
        }
        player.scheduleBuffer(pcmBuf, completionCallbackType: .dataPlayedBack) { [weak self] _ in
            guard finalChunk, let self else { return }
            self.lock.lock()
            let valid = !self.closed && self.generation == gen
            let doneCb = self.onPlayback
            self.lock.unlock()
            if valid {
                doneCb?(PlaybackEvent(generation: gen, utteranceID: utteranceID, sentenceIdx: sentenceIdx, kind: "finished"))
            }
        }
    }

    func flushPlayback() throws -> UInt64 {
        lock.lock()
        if closed {
            lock.unlock()
            return self.generation
        }
        self.generation += 1
        let nextGen = self.generation
        self.startedKeys.removeAll()
        let player = self.playerNode
        let cb = self.onPlayback
        lock.unlock()

        if let player {
            player.stop()
            player.reset()
            player.play()
        }
        cb?(PlaybackEvent(generation: nextGen, utteranceID: 0, sentenceIdx: 0, kind: "flushed"))
        return nextGen
    }

    func close() throws {
        lock.lock()
        if closed {
            lock.unlock()
            return
        }
        closed = true
        onPlayback = nil
        startedKeys.removeAll()
        lock.unlock()

        ring.close()
        teardownEngine()
    }
}

/// makeResampledBuffer 把小端 Int16 单声道 PCM 线性重采样为目标 Float32 AVAudioPCMBuffer。
private func makeResampledBuffer(pcm16: Data, inRate: Int, targetFmt: AVAudioFormat) -> AVAudioPCMBuffer? {
    let inCount = pcm16.count / 2
    guard inCount > 0 else { return nil }
    let outRate = targetFmt.sampleRate
    let outCount = max(1, Int(round(Double(inCount) * outRate / Double(inRate))))
    guard let buf = AVAudioPCMBuffer(pcmFormat: targetFmt, frameCapacity: AVAudioFrameCount(outCount)),
          let dst = buf.floatChannelData?[0] else {
        return nil
    }
    buf.frameLength = AVAudioFrameCount(outCount)
    pcm16.withUnsafeBytes { raw in
        let src = raw.bindMemory(to: Int16.self)
        if inRate == Int(outRate) {
            for i in 0..<inCount {
                dst[i] = Float(Int16(littleEndian: src[i])) / 32768.0
            }
            return
        }
        let step = Double(inCount - 1) / Double(max(1, outCount - 1))
        for i in 0..<outCount {
            let pos = Double(i) * step
            let idx = min(inCount - 1, Int(pos))
            let next = min(inCount - 1, idx + 1)
            let frac = Float(pos - Double(idx))
            let a = Float(Int16(littleEndian: src[idx])) / 32768.0
            let b = Float(Int16(littleEndian: src[next])) / 32768.0
            dst[i] = a + (b - a) * frac
        }
    }
    return buf
}
