import AppKit
import AVFoundation
import SwiftUI

@MainActor final class PanelModel: ObservableObject {
    @Published var text = ""
    @Published var answer: Answer?
    @Published var progress = ""
    @Published var ready = false
    @Published var preparing = false
    @Published var listening = false
    @Published var microphoneDenied = false
    @Published var level = 0.0
    @Published var draft = ""
    @Published var target: WindowContext.Target?
    @Published var context: WindowContext?
    @Published var focusID = 0
    @Published var voiceLabel = "Голос выключен"
    @Published var busyAction = false
    @Published var shortcut = "⌃⌥Пробел"
    @Published var chat = false
    @Published var excerpt: ChatExcerpt?
    @Published var readingChat = false
    @Published var chatHint = ""
    @Published var checkExcerpt = false
    @Published var expanded = false
    @Published var reply: String?
    @Published var copied = false
    private var chatRead: Task<Void,Never>?
    private var chatGeneration = 0
    private var waitingForChat = false
    private let recorder = Recorder()
    let recognizer = Recognizer()
    private var player: AVAudioPlayer?
    private var job: Task<Void,Never>?
    private var serial = 0
    private var unloadTimer: Timer?
    private var idleGeneration = 0
    private let highlight = Highlight()
    var isTesting = false
    var close: () -> Void = {}

    func warm() {
        idleGeneration += 1
        unloadTimer?.invalidate()
        if ready || preparing { return }
        preparing = true
        voiceLabel = "Готовлю голос…"
        recognizer.prepare { [weak self] ok in
            self?.ready = ok
            self?.preparing = false
            self?.voiceLabel = ok ? "Голос готов" : "Нет модели Whisper"
        }
    }

    func hide() {
        stop()
        clearChat()
        text = ""
        context = nil
        scheduleUnload()
    }

    func scheduleUnload() {
        idleGeneration += 1
        let pass = idleGeneration
        unloadTimer?.invalidate()
        unloadTimer = .scheduledTimer(withTimeInterval:600,repeats:false) { [weak self] _ in
            Task { @MainActor in
                guard let self, self.idleGeneration == pass else { return }
                self.recognizer.unload()
                self.ready = false
                self.voiceLabel = "Загрузить модель"
            }
        }
    }

    func stop() {
        serial += 1
        job?.cancel()
        job = nil
        player?.stop()
        player = nil
        recorder.cancel()
        listening = false
        microphoneDenied = false
        progress = ""
        answer = nil
        draft = ""
        target = nil
        reply = nil
        copied = false
        waitingForChat = false
        level = 0
        highlight.clear()
    }

    private func fail(_ error: Error) {
        progress = ""
        answer = Answer(title:"Не получилось",detail:error.localizedDescription)
    }

    func toggleMic() {
        if listening { endRecording(); return }
        stop()
        guard ready else {
            warm()
            if !ready { fail(QuickError("Дождитесь сообщения «Голос готов» и нажмите микрофон")) }
            return
        }
        let pass = serial
        progress = "Включаю микрофон…"
        job = Task { [self] in
            let granted = await AVCaptureDevice.requestAccess(for:.audio)
            guard pass == serial else { return }
            guard granted else {
                microphoneDenied = true
                fail(QuickError("Разрешите доступ к микрофону в настройках macOS или введите команду с клавиатуры"))
                return
            }
            do {
                try recorder.start(onLevel: { [weak self] level, heard in
                    guard let self else { return }
                    self.level = Double(level)
                    let hint = heard ? "Слышу речь" : "Говорите"
                    let state = hint + " · " + self.recorder.inputName
                    if self.progress != state { self.progress = state }
                }, finish: { [weak self] in self?.endRecording() })
                listening = true
                progress = "Говорите · " + recorder.inputName
            } catch { fail(error) }
        }
    }

    private func endRecording() {
        guard listening else { return }
        listening = false
        let pcm: [Float]
        do { pcm = try recorder.take() }
        catch { fail(error); return }
        progress = "Распознаю на Mac…"
        let pass = serial
        recognizer.transcribe(pcm) { [weak self] phrase in
            guard let self, self.serial == pass else { return }
            if phrase.isEmpty { self.fail(QuickError("Повторите команду или введите её вручную")); return }
            self.run(phrase, spoken:true)
        }
    }

    func edit(_ value: String) {
        guard value != text else { return }
        if answer != nil || !progress.isEmpty || target != nil || !draft.isEmpty || reply != nil { stop() }
        text = value
    }

    func selection() {
        stop()
        guard let ctx = context else { fail(QuickError("Откройте панель над нужным приложением")); return }
        let pass = serial
        progress = "Получаю выделение…"
        job = Task {
            do {
                let selected = try await Task.detached { try ctx.selection() }.value
                guard serial == pass else { return }
                text = selected
                // Selected document text is data. Do not interpret it as a command.
                progress = ""
                answer = Answer(title:"Текст из приложения «\(ctx.appName)»",detail:"Можно отредактировать, найти в ассистенте или добавить в поручение.")
                focusID += 1
            } catch { if serial == pass { fail(error) } }
        }
    }

    func run(_ source: String, spoken: Bool = false, override: Intent? = nil) {
        guard !busyAction else { return }
        stop()
        if text != source { text = source }
        let parsed = Intent.parse(source)
        var intent = override ?? (spoken ? Intent.spoken(source) : parsed)
        if chat && override == nil {
            let phrase = source.lowercased().trimmingCharacters(in:.whitespacesAndNewlines)
            if case .guide = intent, phrase.hasPrefix("где "), !phrase.hasPrefix("где кнопка ") { intent = .unknown }
            if case .search = intent, ["в треде","в чате","в переписке","здесь"].contains(where:phrase.contains) {
                intent = .unknown
            }
        }
        let pass = serial
        if chat && checkExcerpt {
            switch intent {
            case .unknown, .draft: return
            default: break
            }
        }
        switch intent {
        case .unknown:
            if chat {
                if readingChat {
                    waitingForChat = true
                    progress = "Жду текст из Чатзона…"
                } else { askChat() }
                return
            }
            answer = Answer(title:spoken ? "Проверьте, что я расслышал" : "Что сделать с этим текстом?",
                            detail:"Исправьте команду, запустите поиск или подготовьте задачу.")
            return
        case .draft(let body):
            if chat {
                guard excerpt != nil else { missingChat(); return }
                expanded = true
                draft = body
                answer = Answer(title:"Передать вопрос агенту?",detail:"В задачу попадут вопрос и показанный фрагмент. Агент может использовать внешнюю модель. В Чатзон ничего не отправится.")
                return
            }
            draft = body
            answer = Answer(title:"Поручение агенту",detail:"Проверьте текст. Задача попадёт в очередь после подтверждения.")
            return
        case .guide(let name), .press(let name):
            guard let ctx = context else { fail(QuickError("Сначала откройте панель над нужным окном")); return }
            let press = intent == .press(name)
            progress = "Ищу кнопку в приложении «\(ctx.appName)»…"
            job = Task {
                do {
                    let hit = try await Task.detached { try ctx.find(name) }.value
                    guard pass == serial else { return }
                    highlight.show(hit.frame)
                    if press { target = hit }
                    answer = Answer(title:"\(ctx.appName) · «\(hit.label)»",
                                    detail:press ? "Проверьте окно и подтвердите одно нажатие." : "Кнопка выделена на 5 секунд.")
                    progress = ""
                } catch { if pass == serial { fail(error) } }
            }
        default:
            progress = "Проверяю…"
            job = Task {
                do {
                    let result = try await Local.lookup(intent)
                    guard pass == serial else { return }
                    progress = ""
                    answer = result
                    if !isTesting, parsed == intent, source.lowercased().hasPrefix("откр"), let link = result.links.last {
                        open(link)
                    }
                } catch { if pass == serial { fail(error) } }
            }
        }
    }

    func confirm() {
        guard !busyAction, !isTesting else { return }
        let body = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let hit = target
        let ctx = context
        let attachment = chat ? excerpt : nil
        if hit == nil && chat && checkExcerpt { return }
        if hit == nil && chat && attachment == nil { missingChat(); return }
        guard !body.isEmpty || (hit != nil && ctx != nil) else { return }
        stop()
        busyAction = true
        let pass = serial
        progress = hit == nil ? "Создаю задачу…" : "Проверяю окно…"
        job = Task {
            defer { busyAction = false }
            do {
                let result: Answer
                if let ctx, let hit {
                    try await Task.detached { try ctx.press(hit) }.value
                    result = Answer(title:"Приложение приняло нажатие «\(hit.label)»")
                } else {
                    result = try await Local.create(body,excerpt:attachment)
                }
                guard serial == pass else { return }
                progress = ""
                answer = result
            } catch {
                if serial == pass {
                    if hit == nil {
                        text = body
                        fail(QuickError("Ответ не получен. Проверьте список задач перед повтором."))
                    } else { fail(error) }
                }
            }
        }
    }

    func leftChat() {
        guard chat, !busyAction, !isTesting else { return }
        if readingChat {
            removeChat()
            chatHint = "Чтение прервано. Вернитесь в Чатзон и обновите фрагмент."
        } else if let excerpt, excerpt.source != .pasted {
            checkExcerpt = true
        }
    }

    func clearChat() {
        chatGeneration += 1
        chatRead?.cancel()
        chatRead = nil
        chat = false
        checkExcerpt = false
        excerpt = nil
        readingChat = false
        chatHint = ""
        expanded = false
        waitingForChat = false
    }

    func refreshChat() {
        guard !busyAction, let ctx = context, !isTesting else { return }
        stop()
        clearChat()
        chat = true
        readingChat = true
        let generation = chatGeneration
        let work = Task.detached(priority:.userInitiated) { try await ChatzoneWindow.read(ctx) }
        chatRead = Task {
            await withTaskCancellationHandler {
                do {
                    let data = try await work.value
                    guard generation == chatGeneration else { return }
                    excerpt = data
                } catch {
                    guard generation == chatGeneration else { return }
                    chatHint = (error as? QuickError)?.localizedDescription ?? "Не удалось прочитать окно. Вставьте фрагмент вручную."
                }
                readingChat = false
                if waitingForChat { askChat() }
            } onCancel: { work.cancel() }
        }
        Task { [weak self] in
            try? await Task.sleep(for:.seconds(5))
            guard let self, generation == self.chatGeneration, self.readingChat else { return }
            self.chatGeneration += 1
            self.chatRead?.cancel()
            self.readingChat = false
            self.chatHint = "Чтение заняло больше пяти секунд. Обновите фрагмент или вставьте его вручную."
            if self.waitingForChat { self.missingChat() }
        }
    }

    func removeChat() {
        guard !busyAction else { return }
        stop()
        clearChat()
        chat = true
        chatHint = "Фрагмент удалён. Обновите его или вставьте другой текст."
    }

    func attach(_ value: String) {
        guard !busyAction else { return }
        let s = value.trimmingCharacters(in:.whitespacesAndNewlines)
        if let link = ChatExcerpt.link(s), excerpt != nil {
            stop()
            excerpt?.permalink = link
            chatHint = ""
            expanded = true
            return
        }
        guard !s.isEmpty, s.count <= ChatExcerpt.limit, !s.hasPrefix("https://") || s.contains(where:\.isWhitespace) else {
            chatHint = "Вставьте текст до 3 000 символов. Ссылку на сообщение можно добавить к готовому фрагменту."
            return
        }
        stop()
        clearChat()
        chat = true
        excerpt = ChatExcerpt(source:.pasted,text:s)
        expanded = true
        focusID += 1
    }

    func requestWindowAccess() {
        if CGPreflightScreenCaptureAccess() || CGRequestScreenCaptureAccess() {
            refreshChat()
        } else {
            NSWorkspace.shared.open(URL(string:"x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture")!)
        }
    }

    private func missingChat() {
        waitingForChat = false
        progress = ""
        draft = ""
        answer = Answer(title:"Переписка не приложена",detail:"Вопрос остался в поле. Добавьте текст из Чатзона и нажмите Enter.")
    }

    private func askChat() {
        waitingForChat = false
        guard let excerpt else { missingChat(); return }
        let question = text.trimmingCharacters(in:.whitespacesAndNewlines)
        guard !question.isEmpty else { progress = ""; return }
        progress = "Готовлю ответ на Mac…"
        let pass = serial
        reply = ""
        guard !isTesting else { return }
        job = Task { [self] in
            do {
                try await ChatReply.stream(question:question,excerpt:excerpt) { [weak self] part in
                    guard let self, self.serial == pass else { return }
                    self.reply = part
                }
                guard serial == pass else { return }
                progress = ""
            } catch {
                guard serial == pass else { return }
                progress = ""
                reply = nil
                answer = Answer(title:"Не получилось ответить на Mac",
                                detail:(error as? QuickError)?.localizedDescription ?? "Проверьте, что Ollama запущена. Можно повторить вопрос или передать его агенту.")
            }
        }
    }

    func copyReply() {
        guard let reply, !reply.isEmpty else { return }
        NSPasteboard.general.clearContents()
        copied = NSPasteboard.general.setString(reply,forType:.string)
    }

    func speak() {
        guard let answer else { return }
        let pass = serial
        progress = "Готовлю звук…"
        player?.stop()
        job = Task {
            do {
                let phrase = ([answer.title,answer.detail] + answer.links.prefix(3).map(\.title))
                    .filter { !$0.isEmpty }.joined(separator:". ").replacingOccurrences(of:" · ",with:", ")
                let wav = try await Local.fetch("voice/speech",post:["text":String(phrase.prefix(285)),"voice":"piper-denis"])
                guard pass == serial else { return }
                progress = ""
                player = try AVAudioPlayer(data:wav)
                player?.play()
            } catch { if serial == pass { fail(error) } }
        }
    }

    func open(_ link: Link) {
        if NSWorkspace.shared.open(link.url) { close() }
        else { fail(QuickError("Не удалось открыть страницу")) }
    }
}
