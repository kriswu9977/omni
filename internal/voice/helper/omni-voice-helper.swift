import Foundation
import AVFoundation
import Speech

// Omni Native macOS Voice Helper (omni-voice-helper)
// Zero-CGO bridge using Apple AVAudioEngine + SFSpeechRecognizer.
//
// Usage:
//   omni-voice-helper permissions [--prompt]
//   omni-voice-helper listen [--locale zh-CN] [--speech] [--wav /path/to.wav] [--silence-ms 1500]
//
// Emits newline-delimited JSON events to stdout:
//   {"kind":"level","level":0.42}
//   {"kind":"partial","text":"你好"}
//   {"kind":"silence","text":"你好，帮我看下代码","wavPath":"..."}
//   {"kind":"final","text":"你好，帮我看下代码","wavPath":"..."}
//   {"kind":"permission","permission":"microphone","error":"..."}
//   {"kind":"error","error":"..."}
//
// Writing "stop\n" to stdin gracefully ends capture, flushes final transcript & WAV, and exits 0.

final class JSONOut {
    private static let lock = NSLock()
    static func emit(_ obj: [String: Any]) {
        lock.lock()
        defer { lock.unlock() }
        guard let data = try? JSONSerialization.data(withJSONObject: obj, options: []),
              var line = String(data: data, encoding: .utf8) else { return }
        line.append("\n")
        if let out = line.data(using: .utf8) {
            FileHandle.standardOutput.write(out)
        }
    }
}

func micStatusString(_ s: AVAuthorizationStatus) -> String {
    switch s {
    case .authorized: return "authorized"
    case .denied: return "denied"
    case .restricted: return "restricted"
    case .notDetermined: return "not_determined"
    @unknown default: return "unknown"
    }
}

func speechStatusString(_ s: SFSpeechRecognizerAuthorizationStatus) -> String {
    switch s {
    case .authorized: return "authorized"
    case .denied: return "denied"
    case .restricted: return "restricted"
    case .notDetermined: return "not_determined"
    @unknown default: return "unknown"
    }
}

func requestMicPermission() -> Bool {
    let cur = AVCaptureDevice.authorizationStatus(for: .audio)
    if cur == .authorized { return true }
    if cur == .denied || cur == .restricted { return false }
    let sem = DispatchSemaphore(value: 0)
    var granted = false
    AVCaptureDevice.requestAccess(for: .audio) { ok in
        granted = ok
        sem.signal()
    }
    _ = sem.wait(timeout: .now() + 30)
    return granted
}

func requestSpeechPermission() -> Bool {
    let cur = SFSpeechRecognizer.authorizationStatus()
    if cur == .authorized { return true }
    if cur == .denied || cur == .restricted { return false }
    let sem = DispatchSemaphore(value: 0)
    var granted = false
    SFSpeechRecognizer.requestAuthorization { status in
        granted = (status == .authorized)
        sem.signal()
    }
    _ = sem.wait(timeout: .now() + 30)
    return granted
}

func runPermissionsCommand(prompt: Bool) -> Int32 {
    if prompt {
        _ = requestMicPermission()
        _ = requestSpeechPermission()
    }
    let mic = micStatusString(AVCaptureDevice.authorizationStatus(for: .audio))
    let sp = speechStatusString(SFSpeechRecognizer.authorizationStatus())
    JSONOut.emit([
        "microphone": mic,
        "speech": sp,
        "helperReady": true,
    ])
    return 0
}

final class ListenSession {
    let locale: String
    let useSpeech: Bool
    let wavPath: String
    let silenceMs: Int

    private let stateLock = NSLock()
    private let audioEngine = AVAudioEngine()
    private var speechRecognizer: SFSpeechRecognizer?
    private var recognitionRequest: SFSpeechAudioBufferRecognitionRequest?
    private var recognitionTask: SFSpeechRecognitionTask?
    private var audioFile: AVAudioFile?
    private var converter: AVAudioConverter?
    private var targetFormat: AVAudioFormat?

    private var latestText: String = ""
    private var hasHeardSpeech: Bool = false
    private var speechFrames: Int = 0
    private var lastActivityTime: Date = Date()
    private var lastLevelEmit: Date = .distantPast
    private var stopping: Bool = false
    private var finished: Bool = false
    private var silenceTimer: DispatchSourceTimer?

    init(locale: String, useSpeech: Bool, wavPath: String, silenceMs: Int) {
        self.locale = locale
        self.useSpeech = useSpeech
        self.wavPath = wavPath
        self.silenceMs = silenceMs
    }

    func start() -> Int32 {
        if !requestMicPermission() {
            JSONOut.emit([
                "kind": "permission",
                "permission": "microphone",
                "error": "麦克风权限未授权，请在「系统设置 → 隐私与安全性 → 麦克风」中允许访问",
            ])
            return 1
        }
        if useSpeech && !requestSpeechPermission() {
            JSONOut.emit([
                "kind": "permission",
                "permission": "speech",
                "error": "语音识别权限未授权，请在「系统设置 → 隐私与安全性 → 语音识别」中允许访问",
            ])
            return 1
        }

        let inputNode = audioEngine.inputNode
        let inputFormat = inputNode.outputFormat(forBus: 0)
        if inputFormat.channelCount == 0 || inputFormat.sampleRate <= 0 {
            JSONOut.emit([
                "kind": "error",
                "error": "未检测到可用麦克风输入设备",
            ])
            return 1
        }

        // Optional WAV recording (16kHz 16-bit mono PCM for Whisper / cloud STT)
        if !wavPath.isEmpty {
            let url = URL(fileURLWithPath: wavPath)
            guard let fmt = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: true) else {
                JSONOut.emit(["kind": "error", "error": "无法创建 16kHz PCM 音频格式"])
                return 1
            }
            do {
                self.audioFile = try AVAudioFile(
                    forWriting: url,
                    settings: fmt.settings,
                    commonFormat: .pcmFormatInt16,
                    interleaved: true
                )
                self.targetFormat = fmt
                self.converter = AVAudioConverter(from: inputFormat, to: fmt)
            } catch {
                JSONOut.emit(["kind": "error", "error": "创建录音文件失败: \(error.localizedDescription)"])
                return 1
            }
        }

        // Optional Apple SFSpeechRecognizer streaming recognition
        if useSpeech {
            let locID = (locale.isEmpty || locale == "auto") ? Locale.current.identifier : locale
            let rec = SFSpeechRecognizer(locale: Locale(identifier: locID)) ?? SFSpeechRecognizer()
            guard let recognizer = rec else {
                JSONOut.emit(["kind": "error", "error": "系统不支持所选语言的语音识别 (\(locID))"])
                return 1
            }
            if !recognizer.isAvailable {
                JSONOut.emit(["kind": "error", "error": "macOS 语音识别服务当前不可用，请检查网络或系统听写设置"])
                return 1
            }
            self.speechRecognizer = recognizer

            let req = SFSpeechAudioBufferRecognitionRequest()
            req.shouldReportPartialResults = true
            if #available(macOS 13.0, *) {
                req.addsPunctuation = true
            }
            self.recognitionRequest = req

            self.recognitionTask = recognizer.recognitionTask(with: req) { [weak self] result, error in
                guard let self = self else { return }
                if let result = result {
                    let text = result.bestTranscription.formattedString
                    var shouldEmitFinal = false
                    var wav = ""
                    self.stateLock.lock()
                    if !self.finished {
                        if text != self.latestText {
                            self.latestText = text
                            if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                self.hasHeardSpeech = true
                                self.lastActivityTime = Date()
                            }
                        }
                        if result.isFinal {
                            shouldEmitFinal = true
                            wav = self.wavPath
                        }
                    }
                    self.stateLock.unlock()

                    if shouldEmitFinal {
                        self.finish(kind: "final", text: text, wavPath: wav)
                    } else if !text.isEmpty {
                        JSONOut.emit(["kind": "partial", "text": text])
                    }
                    return
                }
                if let err = error {
                    self.stateLock.lock()
                    let alreadyStopping = self.stopping || self.finished
                    let fallbackText = self.latestText
                    let wav = self.wavPath
                    self.stateLock.unlock()
                    if alreadyStopping {
                        self.finish(kind: "final", text: fallbackText, wavPath: wav)
                    } else {
                        self.finishError(err.localizedDescription)
                    }
                }
            }
        }

        // Install audio tap for RMS levels, WAV recording, and SFSpeechRecognizer feeding
        inputNode.installTap(onBus: 0, bufferSize: 1024, format: inputFormat) { [weak self] buffer, _ in
            guard let self = self else { return }
            self.handleAudioBuffer(buffer)
        }

        audioEngine.prepare()
        do {
            try audioEngine.start()
        } catch {
            JSONOut.emit(["kind": "error", "error": "启动麦克风采集失败: \(error.localizedDescription)"])
            return 1
        }

        // Optional VAD silence auto-trigger timer (used in hands-free Voice Conversation mode)
        if silenceMs > 0 {
            let timer = DispatchSource.makeTimerSource(queue: DispatchQueue.global(qos: .userInitiated))
            timer.schedule(deadline: .now() + .milliseconds(150), repeating: .milliseconds(100))
            timer.setEventHandler { [weak self] in
                self?.checkSilence()
            }
            timer.resume()
            self.silenceTimer = timer
        }

        // Monitor stdin for graceful "stop\n" or EOF from Go controller
        DispatchQueue.global(qos: .utility).async { [weak self] in
            while let line = readLine() {
                let cmd = line.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                if cmd == "stop" || cmd == "quit" {
                    self?.requestGracefulStop(triggerKind: "final")
                    return
                }
            }
            // Stdin closed (EOF)
            self?.requestGracefulStop(triggerKind: "final")
        }

        RunLoop.main.run()
        return 0
    }

    private func handleAudioBuffer(_ buffer: AVAudioPCMBuffer) {
        stateLock.lock()
        if stopping || finished {
            stateLock.unlock()
            return
        }
        let req = recognitionRequest
        let conv = converter
        let targetFmt = targetFormat
        let file = audioFile
        stateLock.unlock()

        // 1. Feed speech recognizer
        req?.append(buffer)

        // 2. Append converted 16kHz mono PCM to WAV file if recording
        if let conv = conv, let targetFmt = targetFmt, let file = file {
            let ratio = targetFmt.sampleRate / buffer.format.sampleRate
            let outCapacity = AVAudioFrameCount(Double(buffer.frameLength) * ratio) + 64
            if let outBuf = AVAudioPCMBuffer(pcmFormat: targetFmt, frameCapacity: outCapacity) {
                var provided = false
                var convErr: NSError?
                let inputBlock: AVAudioConverterInputBlock = { _, outStatus in
                    if provided {
                        outStatus.pointee = .noDataNow
                        return nil
                    }
                    provided = true
                    outStatus.pointee = .haveData
                    return buffer
                }
                let status = conv.convert(to: outBuf, error: &convErr, withInputFrom: inputBlock)
                if (status == .haveData || status == .inputRanDry) && outBuf.frameLength > 0 {
                    try? file.write(from: outBuf)
                }
            }
        }

        // 3. Compute normalized RMS audio level + voice activity tracking
        let rms = computeRMS(buffer)
        let normLevel = min(1.0, max(0.0, rms * 9.0))
        let now = Date()
        var emitLevel = false

        stateLock.lock()
        if rms > 0.020 {
            speechFrames += 1
            if speechFrames >= 3 {
                hasHeardSpeech = true
            }
            lastActivityTime = now
        }
        if now.timeIntervalSince(lastLevelEmit) >= 0.065 {
            lastLevelEmit = now
            emitLevel = true
        }
        stateLock.unlock()

        if emitLevel {
            JSONOut.emit(["kind": "level", "level": Double(normLevel)])
        }
    }

    private func computeRMS(_ buffer: AVAudioPCMBuffer) -> Float {
        let count = Int(buffer.frameLength)
        guard count > 0, let channelData = buffer.floatChannelData else { return 0 }
        let samples = channelData[0]
        var sum: Float = 0
        for i in 0..<count {
            let s = samples[i]
            sum += s * s
        }
        return sqrt(sum / Float(count))
    }

    private func checkSilence() {
        stateLock.lock()
        if stopping || finished || !hasHeardSpeech {
            stateLock.unlock()
            return
        }
        let elapsedMs = Date().timeIntervalSince(lastActivityTime) * 1000.0
        let threshold = Double(silenceMs)
        stateLock.unlock()

        if elapsedMs >= threshold {
            requestGracefulStop(triggerKind: "silence")
        }
    }

    private func requestGracefulStop(triggerKind: String) {
        stateLock.lock()
        if stopping || finished {
            stateLock.unlock()
            return
        }
        stopping = true
        silenceTimer?.cancel()
        silenceTimer = nil
        let hasSpeechReq = (recognitionRequest != nil)
        let snapshotText = latestText
        let wav = wavPath
        stateLock.unlock()

        stopAudioCapture()
        recognitionRequest?.endAudio()

        if !hasSpeechReq {
            finish(kind: triggerKind, text: snapshotText, wavPath: wav)
            return
        }

        // Wait briefly for Apple SpeechRecognizer to flush its final transcription
        DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + .milliseconds(450)) { [weak self] in
            guard let self = self else { return }
            self.stateLock.lock()
            let txt = self.latestText
            let w = self.wavPath
            self.stateLock.unlock()
            self.finish(kind: triggerKind, text: txt, wavPath: w)
        }
    }

    private func stopAudioCapture() {
        if audioEngine.isRunning {
            audioEngine.stop()
        }
        audioEngine.inputNode.removeTap(onBus: 0)
        stateLock.lock()
        audioFile = nil
        converter = nil
        stateLock.unlock()
    }

    private func finish(kind: String, text: String, wavPath: String) {
        stateLock.lock()
        if finished {
            stateLock.unlock()
            return
        }
        finished = true
        stopping = true
        silenceTimer?.cancel()
        silenceTimer = nil
        stateLock.unlock()

        stopAudioCapture()
        recognitionTask?.cancel()
        recognitionTask = nil
        recognitionRequest = nil

        var payload: [String: Any] = ["kind": kind, "text": text]
        if !wavPath.isEmpty {
            payload["wavPath"] = wavPath
        }
        JSONOut.emit(payload)
        exit(0)
    }

    private func finishError(_ message: String) {
        stateLock.lock()
        if finished {
            stateLock.unlock()
            return
        }
        finished = true
        stopping = true
        silenceTimer?.cancel()
        silenceTimer = nil
        stateLock.unlock()

        stopAudioCapture()
        recognitionTask?.cancel()
        recognitionTask = nil
        recognitionRequest = nil

        JSONOut.emit(["kind": "error", "error": message])
        exit(1)
    }
}

@main
struct OmniVoiceHelper {
    static func main() {
        let args = Array(CommandLine.arguments.dropFirst())
        guard let cmd = args.first else {
            JSONOut.emit(["kind": "error", "error": "missing command (permissions | listen)"])
            exit(2)
        }

        if cmd == "permissions" {
            let prompt = args.contains("--prompt")
            exit(runPermissionsCommand(prompt: prompt))
        }

        if cmd == "listen" {
            var locale = "zh-CN"
            var useSpeech = false
            var wavPath = ""
            var silenceMs = 0

            var i = 1
            while i < args.count {
                switch args[i] {
                case "--locale":
                    if i + 1 < args.count { locale = args[i + 1]; i += 1 }
                case "--speech":
                    useSpeech = true
                case "--wav":
                    if i + 1 < args.count { wavPath = args[i + 1]; i += 1 }
                case "--silence-ms":
                    if i + 1 < args.count { silenceMs = Int(args[i + 1]) ?? 0; i += 1 }
                default:
                    break
                }
                i += 1
            }

            let session = ListenSession(
                locale: locale,
                useSpeech: useSpeech,
                wavPath: wavPath,
                silenceMs: silenceMs
            )
            exit(session.start())
        }

        JSONOut.emit(["kind": "error", "error": "unknown command: \(cmd)"])
        exit(2)
    }
}
