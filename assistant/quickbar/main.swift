import AppKit
import Carbon.HIToolbox

private var hotKey: EventHotKeyRef?
private var handler: EventHandlerRef?

@MainActor final class QuickApp: NSObject, NSApplicationDelegate {
    let panel = Panel()
    private var item: NSStatusItem!
    private var observers: [NSObjectProtocol] = []

    func applicationDidFinishLaunching(_ notification: Notification) {
        item = NSStatusBar.system.statusItem(withLength:NSStatusItem.variableLength)
        item.button?.image = NSImage(systemSymbolName:"waveform.circle",accessibilityDescription:"Ассистент")
        item.button?.action = #selector(click)
        item.button?.target = self
        item.button?.sendAction(on:[.leftMouseUp,.rightMouseUp])
        var type = EventTypeSpec(eventClass:OSType(kEventClassKeyboard),eventKind:UInt32(kEventHotKeyPressed))
        let installed = InstallEventHandler(GetApplicationEventTarget(), { _,_,_ in
            DispatchQueue.main.async { (NSApp.delegate as? QuickApp)?.toggle() }
            return noErr
        },1,&type,nil,&handler)
        let key = EventHotKeyID(signature:0x51554252,id:1)
        if installed != noErr || RegisterEventHotKey(UInt32(kVK_Space),UInt32(controlKey | optionKey),key,
                                                      GetApplicationEventTarget(),0,&hotKey) != noErr {
            panel.model.shortcut = "Через меню"
        }
        if CommandLine.arguments.contains("--verify") {
            print("shortcut", panel.model.shortcut)
            // Release it now. Verification must not respond to real shortcuts.
            if let key = hotKey { UnregisterEventHotKey(key); hotKey = nil }
            if let ref = handler { RemoveEventHandler(ref); handler = nil }
            NSStatusBar.system.removeStatusItem(item)
            Task { await verify(panel) }
            return
        }
        item.button?.toolTip = "Ассистент · " + panel.model.shortcut + " · Правый клик для меню"
        let center = NSWorkspace.shared.notificationCenter
        for name in [NSWorkspace.willSleepNotification, NSWorkspace.sessionDidResignActiveNotification] {
            observers.append(center.addObserver(forName:name,object:nil,queue:.main) { [weak self] _ in
                Task { @MainActor in self?.panel.hide() }
            })
        }
        panel.model.warm()
        if CommandLine.arguments.contains("--show") { panel.show() }
        else { panel.model.scheduleUnload() }
    }

    func applicationWillTerminate(_ notification: Notification) {
        panel.model.stop()
        panel.model.recognizer.shutdown()
        if let hotKey { UnregisterEventHotKey(hotKey) }
        if let handler { RemoveEventHandler(handler) }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !panel.window.isVisible { panel.show() }
        return true
    }

    @objc func toggle() {
        if panel.window.isVisible { panel.hide() } else { panel.show() }
    }

    @objc func click() {
        if NSApp.currentEvent?.type == .rightMouseUp {
            let menu = NSMenu()
            menu.addItem(withTitle:"Показать или скрыть",action:#selector(toggle),keyEquivalent:"").target = self
            menu.addItem(withTitle:"Открыть ассистента в браузере",action:#selector(web),keyEquivalent:"").target = self
            menu.addItem(withTitle:"Разрешить работу с окном…",action:#selector(permissions),keyEquivalent:"").target = self
            menu.addItem(.separator())
            menu.addItem(withTitle:"Завершить",action:#selector(NSApplication.terminate(_:)),keyEquivalent:"q")
            item.menu = menu
            item.button?.performClick(nil)
            item.menu = nil
        } else { toggle() }
    }
    @objc func web() { panel.model.open(Link("Главная",page:"home")) }
    @objc func permissions() {
        let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String:true]
        _ = AXIsProcessTrustedWithOptions(options as CFDictionary)
    }
}

MainActor.assumeIsolated {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let delegate = QuickApp()
    app.delegate = delegate
    withExtendedLifetime(delegate) { app.run() }
}
