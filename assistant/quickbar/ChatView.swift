import AppKit
import SwiftUI

private struct ChatText: View {
    let text: String
    var body: some View {
        // Size short answers to the text and scroll only after six lines.
        Text(verbatim:text).lineLimit(6).fixedSize(horizontal:false,vertical:true)
            .frame(maxWidth:.infinity,alignment:.leading).hidden()
            .overlay {
                ScrollView {
                    Text(verbatim:text).textSelection(.enabled)
                        .frame(maxWidth:.infinity,alignment:.topLeading)
                }
            }
    }
}

struct ChatPreview: View {
    @ObservedObject var model: PanelModel

    var body: some View {
        VStack(alignment:.leading,spacing:7) {
            HStack(spacing:8) {
                if model.readingChat { ProgressView().controlSize(.small) }
                else { Image(systemName:"text.bubble").foregroundStyle(.teal) }
                if let excerpt = model.excerpt {
                    Button { model.expanded.toggle() } label: {
                        HStack(spacing:5) {
                            Text(excerpt.source.rawValue).fontWeight(.medium)
                            Text("· \(excerpt.text.count) зн.").foregroundStyle(.secondary)
                            Image(systemName:model.expanded ? "chevron.up" : "chevron.down").font(.caption)
                        }
                    }.buttonStyle(.plain).help("Проверить весь фрагмент")
                } else {
                    Text(model.readingChat ? "Читаю окно на Mac…" : "Чатзон · нет текста").fontWeight(.medium)
                }
                Spacer()
                if !model.readingChat {
                    Button { model.attach(NSPasteboard.general.string(forType:.string) ?? "") } label: {
                        Text(model.excerpt == nil ? "Вставить текст" : "Вставить текст или ссылку")
                    }.help("Заменить фрагмент из буфера или приложить ссылку на сообщение")
                    Button(action:model.refreshChat) { Image(systemName:"arrow.clockwise") }.help("Прочитать окно заново")
                }
                if model.excerpt != nil || model.readingChat {
                    Button(action:model.removeChat) { Image(systemName:"xmark") }.help("Убрать переписку")
                } else {
                    Button("Без переписки") { model.stop(); model.clearChat() }
                }
            }.controlSize(.small)
            if let excerpt = model.excerpt {
                if model.expanded {
                    ChatText(text:excerpt.text)
                } else {
                    Text(verbatim:excerpt.text.replacingOccurrences(of:"\n",with:"  "))
                        .lineLimit(2,reservesSpace:true).fixedSize(horizontal:false,vertical:true).foregroundStyle(.secondary)
                }
                if let url = excerpt.permalink {
                    HStack {
                        Text(verbatim:url).lineLimit(1).truncationMode(.middle).font(.caption)
                        Button("Убрать ссылку") { model.excerpt?.permalink = nil }.buttonStyle(.link)
                    }
                }
            }
            if model.checkExcerpt {
                HStack {
                    Text("Переписка могла измениться.").foregroundStyle(.secondary)
                    Spacer()
                    Button("Оставить этот фрагмент") { model.checkExcerpt = false }
                    Button("Обновить",action:model.refreshChat)
                }.controlSize(.small)
            }
            if !model.chatHint.isEmpty {
                Text(model.chatHint).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
            }
            if !model.isTesting, !model.readingChat, model.excerpt == nil, !CGPreflightScreenCaptureAccess() {
                Button("Разрешить чтение окна…",action:model.requestWindowAccess).controlSize(.small)
            }
        }.padding(11).background(Color.teal.opacity(0.075),in:RoundedRectangle(cornerRadius:12))
         .disabled(model.busyAction || model.listening)
    }
}

struct ChatActions: View {
    @ObservedObject var model: PanelModel
    var body: some View {
        HStack(spacing:9) {
            if model.reply != nil {
                Button(action:model.copyReply) {
                    Label(model.copied ? "Скопировано" : "Скопировать ответ",systemImage:model.copied ? "checkmark" : "doc.on.doc")
                }
            } else {
                Button("Ответить на Mac") { model.run(model.text,override:.unknown) }
            }
            Button("Передать агенту…") { model.run(model.text,override:.draft(model.text)) }
            Spacer()
            if model.reply != nil { Button("Сбросить") { model.edit("") }.buttonStyle(.link) }
        }.controlSize(.small)
    }
}

struct ChatResult: View {
    @ObservedObject var model: PanelModel
    let reply: String

    var body: some View {
        VStack(alignment:.leading,spacing:10) {
            HStack {
                if !model.progress.isEmpty {
                    ProgressView().controlSize(.small)
                    Text(model.progress)
                    Spacer()
                    Button("Остановить",action:model.stop).controlSize(.small)
                } else {
                    Text("Ответ на Mac").font(.headline)
                    Text("·  по фрагменту переписки").foregroundStyle(.secondary)
                    Spacer()
                }
            }
            if !reply.isEmpty {
                ChatText(text:reply)
            }
            if model.progress.isEmpty { ChatActions(model:model) }
        }
    }
}
