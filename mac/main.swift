// Research Participants for Mac: a window onto the kit, which runs on this Mac
// only while the app is open. All the work is done by the bundled program.
import AppKit
import WebKit

final class App: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate {
    let server = Process()
    let output = Pipe()
    var window: NSWindow!
    var web: WKWebView!
    var home: URL?
    var pending = ""
    var quitting = false

    func applicationDidFinishLaunching(_ note: Notification) {
        makeMenu()
        web = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
        web.navigationDelegate = self
        web.uiDelegate = self
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1200, height: 820),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "Research Participants"
        window.minSize = NSSize(width: 420, height: 480)
        window.contentView = web
        window.center()
        window.setFrameAutosaveName("main")
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        startServer()
    }

    func startServer() {
        server.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/participants")
        server.arguments = ["serve"]
        // A fixed port, so that an assistant's connection keeps working between runs.
        var env = ProcessInfo.processInfo.environment
        if env["PARTICIPANTS_ADDR"] == nil { env["PARTICIPANTS_ADDR"] = "127.0.0.1:8321" }
        env["PARTICIPANTS_URL"] = nil
        // The server watches this pipe and stops if the app goes away for any reason.
        env["PARTICIPANTS_STOP_WITH_PARENT"] = "1"
        server.environment = env
        server.standardInput = Pipe()
        server.standardError = output
        server.standardOutput = output
        output.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let text = String(decoding: handle.availableData, as: UTF8.self)
            FileHandle.standardError.write(Data(text.utf8))
            DispatchQueue.main.async { self?.read(text) }
        }
        server.terminationHandler = { [weak self] _ in DispatchQueue.main.async { self?.stopped() } }
        do { try server.run() } catch { fail(error.localizedDescription) }
    }

    func read(_ text: String) {
        guard home == nil else { return }
        pending += text
        guard let range = pending.range(of: #"is running at (http://127\.0\.0\.1:\d+)"#, options: .regularExpression),
              let url = URL(string: pending[range].replacingOccurrences(of: "is running at ", with: "")) else { return }
        home = url
        web.load(URLRequest(url: url))
    }

    func stopped() {
        if !quitting { fail(pending.isEmpty ? "It stopped without saying why." : String(pending.suffix(600))) }
    }

    func fail(_ why: String) {
        let alert = NSAlert()
        alert.messageText = "Research Participants could not start"
        alert.informativeText = why
        alert.runModal()
        NSApp.terminate(nil)
    }

    func applicationWillTerminate(_ note: Notification) {
        quitting = true
        if server.isRunning { server.terminate(); server.waitUntilExit() }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ app: NSApplication) -> Bool { true }

    // Only the kit itself opens in this window. Anything else goes to the browser.
    func webView(_ web: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { return decisionHandler(.cancel) }
        if url.host == home?.host && url.port == home?.port || url.absoluteString == "about:blank" { return decisionHandler(.allow) }
        if url.scheme == "https" || url.scheme == "mailto" { NSWorkspace.shared.open(url) }
        decisionHandler(.cancel)
    }

    func webView(_ web: WKWebView, decidePolicyFor response: WKNavigationResponse, decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        let disposition = (response.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition") ?? ""
        decisionHandler(disposition.hasPrefix("attachment") || !response.canShowMIMEType ? .download : .allow)
    }

    func webView(_ web: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) { download.delegate = self }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename name: String, completionHandler: @escaping (URL?) -> Void) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = name
        panel.beginSheetModal(for: window) { answer in
            guard answer == .OK, let url = panel.url else { return completionHandler(nil) }
            // The panel has already asked about replacing a file; WebKit needs it out of the way.
            try? FileManager.default.removeItem(at: url)
            completionHandler(url)
        }
    }

    func webView(_ web: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping ([URL]?) -> Void) {
        let panel = NSOpenPanel()
        panel.beginSheetModal(for: window) { completionHandler($0 == .OK ? panel.urls : nil) }
    }

    @objc func goBack() { web.goBack() }
    @objc func reload() { web.reload() }
    @objc func printPage() {
        web.printOperation(with: .shared).runModal(for: window, delegate: nil, didRun: nil, contextInfo: nil)
    }
    @objc func showData() {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        NSWorkspace.shared.open(base.appendingPathComponent("Research Participants"))
    }

    func makeMenu() {
        let bar = NSMenu()
        func menu(_ title: String, _ items: [NSMenuItem]) {
            let item = NSMenuItem(), sub = NSMenu(title: title)
            items.forEach(sub.addItem)
            item.submenu = sub
            bar.addItem(item)
        }
        func item(_ title: String, _ action: Selector, _ key: String, _ target: AnyObject? = nil) -> NSMenuItem {
            let i = NSMenuItem(title: title, action: action, keyEquivalent: key)
            i.target = target
            return i
        }
        menu("Research Participants", [
            item("About Research Participants", #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""),
            item("Show Data Folder", #selector(showData), "", self),
            .separator(),
            item("Hide", #selector(NSApplication.hide(_:)), "h"),
            item("Quit Research Participants", #selector(NSApplication.terminate(_:)), "q"),
        ])
        menu("File", [item("Print…", #selector(printPage), "p", self), item("Close", #selector(NSWindow.performClose(_:)), "w")])
        menu("Edit", [
            item("Undo", Selector(("undo:")), "z"), item("Redo", Selector(("redo:")), "Z"), .separator(),
            item("Cut", #selector(NSText.cut(_:)), "x"), item("Copy", #selector(NSText.copy(_:)), "c"),
            item("Paste", #selector(NSText.paste(_:)), "v"), item("Select All", #selector(NSText.selectAll(_:)), "a"),
        ])
        menu("View", [item("Back", #selector(goBack), "[", self), item("Reload", #selector(reload), "r", self)])
        NSApp.mainMenu = bar
    }
}

let app = NSApplication.shared
let delegate = App()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
