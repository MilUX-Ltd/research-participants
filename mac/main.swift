// Research Participants for Mac: a window onto the kit, which runs on this Mac
// only while the app is open. All the work is done by the bundled program.
import AppKit
import LocalAuthentication
import Security
import WebKit

final class App: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate {
    let server = Process()
    let output = Pipe()
    var window: NSWindow!
    var web: WKWebView!
    var home: URL?
    var pending = ""
    var quitting = false
    var asking = false, sentOn = false, signingOut = false
    // Where the kit leaves a new version of this app, once it has checked its signature.
    let updates = FileManager.default.temporaryDirectory.appendingPathComponent("Research Participants update \(UUID().uuidString)")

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
        env["PARTICIPANTS_APP_PATH"] = Bundle.main.bundlePath
        env["PARTICIPANTS_UPDATE_DIR"] = updates.path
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
        // The kit stops with this code when it has left a new version ready.
        if !quitting && server.terminationReason == .exit && server.terminationStatus == 75 { return update() }
        if !quitting { fail(pending.isEmpty ? "It stopped without saying why." : String(pending.suffix(600))) }
    }

    // Swaps what is inside this app for the new version, then opens it. The app itself
    // stays where it is, so this works for anyone who owns it, administrator or not.
    func update() {
        let files = FileManager.default, app = Bundle.main.bundleURL
        let new = updates.appendingPathComponent("Research Participants.app"), old = updates.appendingPathComponent("old Contents")
        let inside = app.appendingPathComponent("Contents")
        do {
            var code: SecStaticCode?
            guard SecStaticCodeCreateWithPath(new as CFURL, [], &code) == errSecSuccess, let code,
                  SecStaticCodeCheckValidity(code, SecCSFlags(rawValue: kSecCSCheckAllArchitectures | kSecCSCheckNestedCode | kSecCSStrictValidate), nil) == errSecSuccess
            else { throw CocoaError(.executableLoad) }
            try files.moveItem(at: inside, to: old)
            do { try files.moveItem(at: new.appendingPathComponent("Contents"), to: inside) } catch {
                try files.moveItem(at: old, to: inside)
                throw error
            }
        } catch {
            fail("The new version could not be put in place: \(error.localizedDescription) Open the app again to carry on with the version you have.", "Research Participants was not updated")
            return
        }
        // Finder and the Dock look again when the date changes.
        try? files.setAttributes([.modificationDate: Date()], ofItemAtPath: app.path)
        let open = NSWorkspace.OpenConfiguration()
        open.createsNewApplicationInstance = true
        open.environment = ProcessInfo.processInfo.environment.filter { $0.key.hasPrefix("PARTICIPANTS_") }
        NSWorkspace.shared.openApplication(at: app, configuration: open) { _, error in
            DispatchQueue.main.async {
                if let error { self.fail("It was updated, but could not be opened: \(error.localizedDescription)", "Open Research Participants again") } else { NSApp.terminate(nil) }
            }
        }
    }

    func fail(_ why: String, _ what: String = "Research Participants could not start") {
        let alert = NSAlert()
        alert.messageText = what
        alert.informativeText = why
        alert.runModal()
        NSApp.terminate(nil)
    }

    func applicationWillTerminate(_ note: Notification) {
        quitting = true
        if server.isRunning { server.terminate(); server.waitUntilExit() }
        try? FileManager.default.removeItem(at: updates)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ app: NSApplication) -> Bool { true }

    // Only the kit itself opens in this window. Anything else goes to the browser.
    func webView(_ web: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { return decisionHandler(.cancel) }
        if url.host == home?.host && url.port == home?.port || url.absoluteString == "about:blank" { return decisionHandler(.allow) }
        if url.scheme == "research-participants" {
            decisionHandler(.cancel)
            if url.absoluteString.hasSuffix(":unlock") { unlock() } else if url.absoluteString.hasSuffix(":new-password") { newPassword() }
            return
        }
        if url.path == "/logout" && url.host == home?.host { signingOut = true }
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

    // A way back in for someone with no other administrator to ask.
    @objc func newPassword() {
        checkOwner("choose a new password for Research Participants", "A new password could not be set", openIfNoPassword: true) { self.openLink("new-password") }
    }

    @objc func unlock() {
        checkOwner("unlock Research Participants", "Research Participants could not be unlocked", openIfNoPassword: false) { self.openLink("unlock") }
    }

    // The bundled program makes a link that works once. Anyone using this Mac account
    // could run it, so this first checks that the person here is its owner and not a passer-by.
    func checkOwner(_ reason: String, _ failed: String, openIfNoPassword: Bool, then go: @escaping () -> Void) {
        guard home != nil, !asking else { return }
        let owner = LAContext()
        var problem: NSError?
        guard owner.canEvaluatePolicy(.deviceOwnerAuthentication, error: &problem) else {
            // A Mac account with no password has nothing to check.
            if openIfNoPassword && problem?.code == LAError.passcodeNotSet.rawValue { return go() }
            return tell(failed, problem?.localizedDescription ?? "Your Mac could not check that it is you.")
        }
        asking = true
        owner.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) { good, error in
            DispatchQueue.main.async {
                self.asking = false
                if good { return go() }
                let code = (error as? LAError)?.code
                if code != .userCancel && code != .systemCancel && code != .appCancel {
                    self.tell(failed, error?.localizedDescription ?? "Your Mac could not check that it is you.")
                }
            }
        }
    }

    func openLink(_ command: String) {
        let maker = Process(), out = Pipe()
        maker.executableURL = server.executableURL
        maker.arguments = [command]
        maker.environment = server.environment
        maker.standardOutput = out
        maker.standardError = out
        do { try maker.run() } catch { return tell("That did not work", error.localizedDescription) }
        let text = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        maker.waitUntilExit()
        guard maker.terminationStatus == 0, let home,
              let path = text.range(of: #"/login/(new|unlock)/[\w-]+"#, options: .regularExpression),
              let url = URL(string: String(text[path]), relativeTo: home) else {
            return tell("That did not work", text)
        }
        web.load(URLRequest(url: url))
    }

    // When the kit sends someone to sign in, ask for Touch ID at once if they use it.
    // Not after they sign out or cancel: then the page and its button wait for them.
    func webView(_ web: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) { sentOn = false }
    func webView(_ web: WKWebView, didReceiveServerRedirectForProvisionalNavigation navigation: WKNavigation!) { sentOn = true }
    func webView(_ web: WKWebView, didFinish navigation: WKNavigation!) {
        let ask = sentOn && !signingOut && web.url?.path == "/login"
        signingOut = false
        guard ask else { return }
        web.evaluateJavaScript(#"document.querySelector('a[href="research-participants:unlock"]') !== null"#) { found, _ in
            if found as? Bool == true { self.unlock() }
        }
    }

    func tell(_ what: String, _ why: String) {
        let alert = NSAlert()
        alert.messageText = what
        alert.informativeText = why
        alert.beginSheetModal(for: window)
    }

    @objc func showUpdates() { if let home { web.load(URLRequest(url: home.appendingPathComponent("updates"))) } }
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
            item("Check for Updates…", #selector(showUpdates), "", self),
            item("Choose a New Password…", #selector(newPassword), "", self),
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
