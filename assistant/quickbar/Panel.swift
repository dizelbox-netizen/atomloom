import SwiftUI
import AppKit

struct QuickView: View {
    @ObservedObject var model: PanelModel
    @FocusState private var typing: Bool

    var body: some View {
        VStack(alignment:.leading,spacing:14) {
            HStack(spacing:8) {
                Image(systemName:"waveform.circle.fill").font(.system(size:19)).foregroundStyle(.teal)
                Text("Ассистент").font(.headline)
                if let app = model.context?.appName {
                    Text("·  " + app).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                }
                Spacer()
                HStack(spacing:5) {
                    Circle().fill(model.ready ? Color.teal : Color.secondary.opacity(0.5)).frame(width:6,height:6)
                    Text(model.voiceLabel).font(.caption).foregroundStyle(.secondary)
                }.fixedSize()
                Text(model.shortcut).font(.caption).foregroundStyle(.secondary)
                    .padding(.horizontal,6).padding(.vertical,3)
                    .background(.quaternary,in:RoundedRectangle(cornerRadius:5))
                Button(action:model.close) { Image(systemName:"xmark.circle.fill").font(.system(size:17)) }
                    .buttonStyle(.plain).foregroundStyle(.secondary).help("Скрыть панель · Esc")
            }
            if model.chat { ChatPreview(model:model).fixedSize(horizontal:false,vertical:true) }
            HStack(spacing:12) {
                TextField(model.chat ? "Спросите о переписке или введите команду" : "Введите команду или спросите голосом",text:Binding(get:{model.text},set:model.edit),axis:.vertical)
                    .focused($typing).lineLimit(1...3).fixedSize(horizontal:false,vertical:true).textFieldStyle(.plain).font(.system(size:17))
                    .onSubmit { if !model.text.isEmpty { model.run(model.text) } }
                Button(action:model.toggleMic) {
                    Image(systemName:model.listening ? "stop.fill" : "mic.fill").frame(width:28,height:28)
                        .foregroundStyle(model.listening ? .white : .primary)
                        .background(model.listening ? Color.red : Color.secondary.opacity(0.12),in:Circle())
                }.buttonStyle(.plain).keyboardShortcut("d",modifiers:.command)
                    .disabled(model.preparing).help("Начать или завершить запись · ⌘D")
                Button { model.run(model.text) } label: {
                    Image(systemName:"arrow.up").font(.system(size:15,weight:.semibold)).frame(width:28,height:28)
                        .foregroundStyle(.white).background(Color.accentColor,in:Circle())
                }.buttonStyle(.plain).disabled(model.text.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty || model.listening)
                    .help("Выполнить команду · Enter")
            }.padding(12).background(.background.opacity(0.82),in:RoundedRectangle(cornerRadius:13))
                .overlay(RoundedRectangle(cornerRadius:13).stroke(Color.primary.opacity(0.13)))
                .disabled(model.busyAction)
            if let reply = model.reply {
                ChatResult(model:model,reply:reply)
            } else if !model.progress.isEmpty {
                HStack {
                    if model.listening {
                        ProgressView(value:model.level).frame(width:68).tint(.red)
                    } else { ProgressView().controlSize(.small) }
                    Text(model.progress).foregroundStyle(.secondary).lineLimit(2).truncationMode(.middle)
                    Spacer()
                    if !model.busyAction { Button("Отменить",action:model.stop) }
                }
            } else if let answer = model.answer {
                HStack {
                    Text(answer.title).font(.system(size:16,weight:.semibold)).lineLimit(2)
                    Spacer()
                    if model.target == nil && model.draft.isEmpty {
                        Button(action:model.speak) { Image(systemName:"speaker.wave.2") }
                            .buttonStyle(.plain).help("Прочитать вслух")
                    }
                    Button("Сбросить") { model.edit(""); typing = true }.buttonStyle(.link)
                }
                if !answer.detail.isEmpty { Text(answer.detail).foregroundStyle(.secondary).lineLimit(3).fixedSize(horizontal:false,vertical:true) }
                if model.microphoneDenied {
                    Button("Настройки доступа к микрофону") {
                        NSWorkspace.shared.open(URL(string:"x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!)
                    }
                } else if !answer.links.isEmpty {
                    VStack(spacing:6) {
                        ForEach(Array(answer.links.enumerated()),id:\.offset) { _,link in
                            Button { model.open(link) } label: {
                                HStack {
                                    Text(link.title).lineLimit(1).truncationMode(.tail)
                                    Spacer()
                                    Image(systemName:"arrow.up.right").font(.caption)
                                }.frame(maxWidth:.infinity,alignment:.leading).padding(.vertical,3)
                                    .contentShape(Rectangle())
                            }.buttonStyle(.link).help(link.title)
                        }
                    }
                }
                if let target = model.target {
                    Button("Нажать «\(target.label)»",action:model.confirm).buttonStyle(.borderedProminent)
                } else if !model.draft.isEmpty {
                    if !model.chat || model.draft != model.text {
                        Text(model.draft).lineLimit(2).foregroundStyle(.secondary)
                    }
                    HStack {
                        Button(model.chat ? "Создать задачу с перепиской" : "Создать задачу",action:model.confirm)
                            .buttonStyle(.borderedProminent).disabled(model.checkExcerpt)
                        if model.chat { Button("Отменить",action:model.stop) }
                    }
                } else if model.chat && !model.microphoneDenied && answer.links.isEmpty && !model.text.isEmpty {
                    if model.excerpt != nil { ChatActions(model:model) }
                } else if !model.microphoneDenied && answer.links.isEmpty && !model.text.isEmpty {
                    HStack {
                        Button("Найти в ассистенте") { model.run(model.text,override:.search(model.text)) }
                        Button("Подготовить задачу") { model.run(model.text,override:.draft(model.text)) }
                    }
                }
            } else if model.chat {
                HStack {
                    Button("О чём речь?") { model.run("Кратко объясни, что обсуждают и какие вопросы остались открыты.") }
                    Button("Что ответить?") { model.run("Подготовь короткий ответ коллегам по этой переписке.") }
                    Button("Что проверить?") { model.run("Что нужно проверить в первую очередь и почему?") }
                    Spacer()
                    if !model.text.isEmpty {
                        Button("Передать агенту…") { model.run(model.text,override:.draft(model.text)) }
                    }
                }.controlSize(.small).disabled(model.excerpt == nil)
                Text("Enter или голос — ответ на Mac. Задача появится только после подтверждения.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                HStack(spacing:7) {
                    shortcut("Входящие","tray","Входящие")
                    shortcut("Задачи","checklist","Задачи")
                    shortcut("Результаты","checkmark.circle","Результаты")
                    shortcut("Очередь","chart.bar","Очередь")
                    Spacer()
                    Button(action:model.selection) { Label("Взять текст",systemImage:"text.cursor") }
                        .help("Взять выделенный текст из исходного окна").disabled(model.context == nil)
                }.controlSize(.small)
                Text("«Найди срок отгрузки»   ·   «Где кнопка…»   ·   «Создай задачу…»")
                    .font(.callout).foregroundStyle(.secondary)
            }
        }.padding(20).frame(width:622,alignment:.leading)
            .background(.regularMaterial,in:RoundedRectangle(cornerRadius:20))
            .overlay(RoundedRectangle(cornerRadius:20).stroke(.primary.opacity(0.12)))
            .onAppear { typing = true }
            .onChange(of:model.focusID) { _,_ in typing = true }
    }

    func shortcut(_ title: String, _ image: String, _ text: String) -> some View {
        Button { model.run(text) } label: { Label(title,systemImage:image) }
    }
}

final class QuickPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
    var escape: (() -> Void)?
    var submit: (() -> Void)?
    var lostFocus: (() -> Void)?
    override func resignKey() {
        super.resignKey()
        lostFocus?()
    }
    override func cancelOperation(_ sender: Any?) { escape?() }
    override func sendEvent(_ event: NSEvent) {
        if event.type == .keyDown && event.keyCode == 53 { escape?(); return }
        if event.type == .keyDown && (event.keyCode == 36 || event.keyCode == 76)
            && event.modifierFlags.intersection([.shift,.control,.command,.option]).isEmpty
            && (firstResponder as? NSTextView)?.hasMarkedText() != true {
            if !event.isARepeat { submit?() }
            return
        }
        super.sendEvent(event)
    }
}

@MainActor final class Panel {
    let model = PanelModel()
    let window: QuickPanel
    let host: NSHostingView<QuickView>
    init() {
        window = QuickPanel(contentRect:NSRect(x:0,y:0,width:622,height:200),
                            styleMask:[.borderless,.nonactivatingPanel,.fullSizeContentView],
                            backing:.buffered,defer:false)
        host = NSHostingView(rootView:QuickView(model:model))
        window.level = .floating
        window.collectionBehavior = [.canJoinAllSpaces,.fullScreenAuxiliary,.transient]
        window.hidesOnDeactivate = false
        window.backgroundColor = .clear
        window.isOpaque = false
        window.hasShadow = true
        window.isMovableByWindowBackground = true
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        host.sizingOptions = [.minSize,.intrinsicContentSize,.maxSize]
        window.contentView = host
        window.escape = { [weak self] in self?.hide() }
        window.lostFocus = { [weak self] in self?.model.leftChat() }
        window.submit = { [weak self] in
            guard let model = self?.model, !model.busyAction else { return }
            if model.listening { model.toggleMic() }
            else if !model.text.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty { model.run(model.text) }
        }
        model.close = { [weak self] in self?.hide() }
        host.layoutSubtreeIfNeeded()
    }

    func show(test: Bool = false) {
        if !test && model.isTesting { return }
        if !test, let app = NSWorkspace.shared.frontmostApplication,app.processIdentifier != getpid() {
            model.context = WindowContext(pid:app.processIdentifier,appName:app.localizedName ?? "Окно")
            if app.bundleIdentifier == ChatzoneWindow.bundle { model.refreshChat() }
        }
        let screen = NSScreen.screens.first(where:{ $0.frame.contains(NSEvent.mouseLocation) }) ?? NSScreen.main
        let area = screen?.visibleFrame ?? .zero
        let size = host.fittingSize
        window.setFrame(NSRect(x:test ? -15000 : area.midX - size.width/2,
                               y:test ? -15000 : area.maxY - size.height - 28,
                               width:size.width,height:size.height),display:false)
        window.makeKeyAndOrderFront(nil)
        model.focusID += 1
        if !test { model.warm() }
    }

    func hide() {
        window.orderOut(nil)
        model.hide()
    }
}
