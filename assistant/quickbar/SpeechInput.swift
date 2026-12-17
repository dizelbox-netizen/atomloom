import AVFoundation
import Accelerate

// The MacBook array can provide several independent channels. Don't assume channel 0
// is connected, and don't average potentially out-of-phase inputs.
final class MicChannel {
    private var index = 0
    func copy(_ buffer: AVAudioPCMBuffer) -> [Float] {
        let n = Int(buffer.frameLength), count = Int(buffer.format.channelCount)
        guard n > 0, count > 0, let planes = buffer.floatChannelData else { return [] }
        let stride = buffer.stride
        var best: Float = 0
        var chosen = 0
        for i in 0..<count {
            var rms: Float = 0
            vDSP_rmsqv(planes[i], stride, &rms, vDSP_Length(n))
            // Stay on the same channel when the signals are nearly equal.
            let weight = i == index ? rms * 1.6 : rms
            if weight > best { best = weight; chosen = i }
        }
        if best > 0 { index = chosen }
        let pointer = planes[chosen]
        if stride == 1 { return Array(UnsafeBufferPointer(start:pointer,count:n)) }
        return (0..<n).map { pointer[$0*stride] }
    }
}

final class SpeechInput {
    private let detector: UnsafeMutableRawPointer
    private var pcm = [Float]()
    private var processed = 0
    private var candidate = 0
    private var start: Int?
    private var lastSpeech = 0
    private var peak: Float = 0
    private var gain: Float = 1
    private let from: AVAudioFormat
    private let to: AVAudioFormat
    private let converter: AVAudioConverter
    private(set) var voice = false
    private(set) var level: Float = 0
    private(set) var ended = false
    private(set) var hasSignal = false
    private(set) var hasFrames = false
    private static let chunk = 512
    private static let tail = 11 * chunk // 352 ms at 16 kHz
    private static let limit = 20 * 16000

    init(rate: Double) throws {
        guard rate.isFinite, rate > 0,
              let source = AVAudioFormat(standardFormatWithSampleRate:rate,channels:1),
              let target = AVAudioFormat(standardFormatWithSampleRate:16000,channels:1),
              let stream = AVAudioConverter(from:source,to:target) else {
            throw QuickError("Не удалось прочитать формат микрофона")
        }
        guard let path = Bundle.main.path(forResource:"ggml-silero-v6.2.0",ofType:"bin"),
              let vad = qb_detector(path) else { throw QuickError("Не удалось загрузить детектор речи") }
        detector = vad
        from = source
        to = target
        converter = stream
        pcm.reserveCapacity(Self.limit)
    }
    deinit { qb_release_detector(detector) }

    func append(_ block: [Float]) throws {
        guard !block.isEmpty, !ended else { return }
        hasFrames = true
        let rms = vDSP.rootMeanSquare(block)
        if rms > 0.00001 { hasSignal = true }
        level = min(1,max(0,(20*log10(max(rms,0.000001)) + 78)/60))
        if from.sampleRate == 16000 {
            pcm += block
        } else {
            guard let input = AVAudioPCMBuffer(pcmFormat:from,frameCapacity:UInt32(block.count)),
                  let output = AVAudioPCMBuffer(pcmFormat:to,frameCapacity:UInt32(ceil(Double(block.count)*16000/from.sampleRate))+128)
            else { throw QuickError("Не удалось подготовить запись") }
            input.frameLength = input.frameCapacity
            input.floatChannelData![0].update(from:block,count:block.count)
            var used = false
            var error: NSError?
            let status = converter.convert(to:output,error:&error) { _,state in
                if used { state.pointee = .noDataNow; return nil }
                used = true
                state.pointee = .haveData
                return input
            }
            guard status != .error, error == nil else { throw QuickError("Не удалось преобразовать звук микрофона") }
            pcm.append(contentsOf:UnsafeBufferPointer(start:output.floatChannelData![0],count:Int(output.frameLength)))
        }
        while processed + Self.chunk <= pcm.count && !ended {
            let end = processed + Self.chunk
            let frame = pcm[processed..<end]
            // Give quiet speech headroom, but don't normalize background noise to full scale.
            let maxValue = vDSP.maximumMagnitude(frame)
            peak = max(peak * 0.97,maxValue)
            gain = min(24,max(1,0.13 / max(peak,0.00001)))
            let normalized = vDSP.multiply(gain,frame)
            let probability = qb_probability(detector,normalized,Int32(Self.chunk))
            guard probability >= 0 else { throw QuickError("Не удалось определить начало речи. Повторите запись") }
            if probability >= (voice ? 0.27 : 0.5) {
                candidate += 1
                lastSpeech = end
                if !voice && candidate >= 3 {
                    start = max(0, end - 8000)
                    voice = true
                }
            } else if !voice { candidate = max(0,candidate-1) }
            processed = end
            ended = (voice && processed - lastSpeech >= Self.tail) || processed >= Self.limit
        }
    }

    func finish() throws -> [Float] {
        guard hasSignal else {
            throw QuickError("Микрофон не передаёт звук. Проверьте устройство и уровень входа в настройках звука macOS")
        }
        guard let start, voice else {
            throw QuickError("Звук есть, но речь не обнаружена. Скажите «Покажи входящие» после включения микрофона")
        }
        let end = min(pcm.count, Self.limit, lastSpeech + Self.tail)
        var speech = Array(pcm[start..<end])
        let boost = min(40,0.75 / max(vDSP.maximumMagnitude(speech),0.0001))
        if boost > 1.2 { speech = vDSP.multiply(boost,speech) }
        return speech
    }
}
