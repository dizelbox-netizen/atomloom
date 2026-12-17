import AVFoundation

final class Recognizer {
    private let queue = DispatchQueue(label: "assistant.whisper", qos: .userInitiated)
    private var model: UnsafeMutableRawPointer?

    func prepare(_ ready: @escaping (Bool) -> Void) {
        queue.async {
            if self.model == nil {
                let path = NSHomeDirectory() + "/.whisper/ggml-small.bin"
                if FileManager.default.isReadableFile(atPath: path) {
                    self.model = qb_load(path)
                    // Compile the decoder once, without touching any input device.
                    _ = self.decode([Float](repeating: 0, count: 16000))
                }
            }
            let ok = self.model != nil
            DispatchQueue.main.async { ready(ok) }
        }
    }

    private func decode(_ pcm: [Float]) -> String {
        var bytes = [CChar](repeating: 0, count: 4096)
        let n = Int32(bytes.count)
        guard qb_transcribe(model, pcm, Int32(pcm.count), &bytes, n) else { return "" }
        return String(cString: bytes).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    func transcribe(_ pcm: [Float], completion: @escaping (String) -> Void) {
        queue.async {
            let text = self.decode(pcm)
            DispatchQueue.main.async { completion(text) }
        }
    }

    func shutdown() {
        queue.sync { qb_free(model); model = nil }
    }

    func unload() {
        queue.async { qb_free(self.model); self.model = nil }
    }
}

// The input tap copies only the current block. Recording state lives on the main thread.
final class Recorder {
    private var engine: AVAudioEngine?
    private var session: SpeechInput?
    private var generation = 0
    private var timer: Timer?
    private var lastError: Error?
    private(set) var inputName = ""

    func cancel() {
        generation += 1
        timer?.invalidate()
        timer = nil
        if let engine {
            engine.inputNode.removeTap(onBus: 0)
            engine.stop()
        }
        engine = nil
        session = nil
        lastError = nil
    }

    func start(onLevel: @escaping (Float,Bool) -> Void, finish: @escaping () -> Void) throws {
        cancel()
        let pass = generation
        let audio = AVAudioEngine()
        let node = audio.inputNode
        let format = node.outputFormat(forBus:0)
        guard format.channelCount > 0, format.sampleRate > 0, format.commonFormat == .pcmFormatFloat32 else {
            throw QuickError("Нет доступного микрофона. Проверьте настройки звука macOS")
        }
        let stream = try SpeechInput(rate:format.sampleRate)
        inputName = AVCaptureDevice.default(for:.audio)?.localizedName ?? "Микрофон"
        engine = audio
        session = stream
        let channel = MicChannel()
        node.installTap(onBus:0,bufferSize:1024,format:format) { [weak self] buffer, _ in
            let block = channel.copy(buffer)
            DispatchQueue.main.async {
                guard let self, self.generation == pass else { return }
                do {
                    try stream.append(block)
                    onLevel(stream.level,stream.voice)
                    if stream.ended { finish() }
                } catch {
                    self.lastError = error
                    finish()
                }
            }
        }
        do { try audio.start() } catch { cancel(); throw error }
        timer = Timer.scheduledTimer(withTimeInterval:20,repeats:false) { [weak self] _ in
            if self?.generation == pass { finish() }
        }
        // Distinguish a missing/zero stream from a person waiting to speak.
        DispatchQueue.main.asyncAfter(deadline:.now()+2.5) { [weak self] in
            guard let self, self.generation == pass, let session = self.session else { return }
            if !session.hasFrames || !session.hasSignal { finish() }
        }
    }

    func take() throws -> [Float] {
        defer { cancel() }
        if let lastError { throw lastError }
        guard let session else { throw QuickError("Микрофон отключился") }
        return try session.finish()
    }
}
