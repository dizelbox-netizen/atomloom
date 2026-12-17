import AppKit
import ApplicationServices

// Look only in the window chosen when the bar opens. No images, clipboard or keystroke capture.
struct WindowContext {
    let pid: pid_t
    let appName: String
    struct Target {
        let window: AXUIElement
        let control: AXUIElement
        let frame: CGRect
        let label: String
    }
    private func check() throws -> AXUIElement {
        guard AXIsProcessTrusted() else {
            throw QuickError("Для работы с окном разрешите «Ассистенту» универсальный доступ в настройках macOS")
        }
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid, pid != getpid() else {
            throw QuickError("Активное приложение сменилось. Откройте панель над нужным окном ещё раз")
        }
        let app = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(app, 0.12)
        return app
    }

    private func attr(_ node: AXUIElement, _ key: String) -> CFTypeRef? {
        var value: CFTypeRef?
        return AXUIElementCopyAttributeValue(node, key as CFString, &value) == .success ? value : nil
    }

    private func element(_ node: AXUIElement, _ key: String) -> AXUIElement? {
        guard let val = attr(node, key), CFGetTypeID(val) == AXUIElementGetTypeID() else { return nil }
        return (val as! AXUIElement)
    }

    func selection(excludeInput: Bool = false) throws -> String {
        let app = try check()
        guard let field = element(app,kAXFocusedUIElementAttribute),
              attr(field,kAXSubroleAttribute) as? String != "AXSecureTextField",
              !excludeInput || (!["AXTextField","AXTextArea","AXComboBox"].contains(attr(field,kAXRoleAttribute) as? String ?? "")
                  && attr(field,"AXEditable") as? Bool != true),
              let value = attr(field,kAXSelectedTextAttribute) as? String, !value.isEmpty else {
            throw QuickError("Выделите текст в исходном приложении. Если оно не поддерживает выделение, вставьте текст вручную")
        }
        guard value.count <= 4000 else { throw QuickError("Выделите фрагмент до 4 000 символов") }
        return value
    }

    func find(_ label: String) throws -> Target {
        let app = try check()
        guard let window = element(app,kAXFocusedWindowAttribute) else { throw QuickError("Нет доступного окна") }
        let wanted = label.trimmingCharacters(in: .punctuationCharacters.union(.whitespaces))
        guard !wanted.isEmpty else { throw QuickError("Укажите название кнопки") }
        let start = ProcessInfo.processInfo.systemUptime
        let roles = [kAXButtonRole, kAXCheckBoxRole, kAXRadioButtonRole, kAXPopUpButtonRole]
        var nodes = [window], i = 0
        var found: Target?
        while i < nodes.count {
            if nodes.count > 450 || ProcessInfo.processInfo.systemUptime - start > 0.45 {
                throw QuickError("Слишком много элементов. Выберите более простое окно")
            }
            let node = nodes[i]
            i += 1
            if let role = attr(node,kAXRoleAttribute) as? String, roles.contains(role) {
                let name = [kAXTitleAttribute,kAXDescriptionAttribute].compactMap { attr(node,$0) as? String }
                    .first { $0.localizedCaseInsensitiveCompare(wanted) == .orderedSame }
                if let name, let frame = bounds(node), !frame.isEmpty {
                    if found != nil { throw QuickError("Нашёл несколько кнопок с таким названием") }
                    found = Target(window:window,control:node,frame:frame,label:name)
                }
            }
            if let children = attr(node,kAXChildrenAttribute) as? [AXUIElement] {
                nodes.append(contentsOf: children.prefix(451))
            }
        }
        guard let found else { throw QuickError("Не нашёл кнопку «\(wanted)» в окне \(appName)") }
        return found
    }

    func press(_ target: Target) throws {
        let live = try find(target.label)
        guard CFEqual(live.window,target.window), CFEqual(live.control,target.control),
              live.frame == target.frame, attr(live.control,kAXEnabledAttribute) as? Bool == true,
              NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else {
            throw QuickError("Окно изменилось. Нажатие отменено")
        }
        guard AXUIElementPerformAction(live.control,kAXPressAction as CFString) == .success
        else { throw QuickError("Приложение не подтвердило нажатие") }
    }

    private func bounds(_ node: AXUIElement) -> CGRect? {
        var p = CGPoint.zero, s = CGSize.zero
        guard let origin = attr(node,kAXPositionAttribute), let size = attr(node,kAXSizeAttribute),
              CFGetTypeID(origin) == AXValueGetTypeID(), CFGetTypeID(size) == AXValueGetTypeID(),
              AXValueGetValue(origin as! AXValue,.cgPoint,&p),
              AXValueGetValue(size as! AXValue,.cgSize,&s) else { return nil }
        return CGRect(origin:p,size:s)
    }
}

@MainActor final class Highlight {
    private var panel: NSPanel?
    func clear() { panel?.orderOut(nil); panel = nil }
    func show(_ rect: CGRect) {
        clear()
        guard let screen = NSScreen.screens.first else { return }
        let frame = CGRect(x:rect.minX,y:screen.frame.maxY - rect.maxY,width:rect.width,height:rect.height).insetBy(dx:-5,dy:-5)
        let box = NSPanel(contentRect:frame,styleMask:[.nonactivatingPanel,.borderless],backing:.buffered,defer:false)
        box.backgroundColor = .clear
        box.isOpaque = false
        box.level = .floating
        box.ignoresMouseEvents = true
        box.contentView?.wantsLayer = true
        box.contentView?.layer?.borderColor = NSColor.systemTeal.cgColor
        box.contentView?.layer?.borderWidth = 3
        box.contentView?.layer?.cornerRadius = 8
        box.orderFrontRegardless()
        panel = box
        DispatchQueue.main.asyncAfter(deadline:.now()+5) { [weak self,weak box] in
            if self?.panel === box { self?.clear() }
        }
    }
}
