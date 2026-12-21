import SwiftUI
import WebKit

private enum ServiceOrigin {
    static let url = URL(string: "https://aic.seami.cloud/")!

    static func allows(_ candidate: URL?) -> Bool {
        guard let candidate,
              let components = URLComponents(url: candidate, resolvingAgainstBaseURL: false) else { return false }
        return components.scheme?.lowercased() == "https"
            && components.host?.lowercased() == url.host
            && components.user == nil && components.password == nil
            && (components.port == nil || components.port == 443)
    }
}

struct ServiceView: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> ServiceController { ServiceController() }
    func updateUIViewController(_ uiViewController: ServiceController, context: Context) {}
}

final class ServiceController: UIViewController, WKNavigationDelegate {
    private var webView: WKWebView!
    private let recovery = UIStackView()

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .systemBackground

        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default()
        config.defaultWebpagePreferences.allowsContentJavaScript = true
        config.limitsNavigationsToAppBoundDomains = true
        webView = WKWebView(frame: .zero, configuration: config)
        webView.navigationDelegate = self
        webView.allowsBackForwardNavigationGestures = true
        webView.scrollView.bounces = false
        if #available(iOS 16.4, *) { webView.isInspectable = false }
        webView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(webView)
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            webView.topAnchor.constraint(equalTo: safe.topAnchor),
            webView.bottomAnchor.constraint(equalTo: safe.bottomAnchor),
            webView.leadingAnchor.constraint(equalTo: safe.leadingAnchor),
            webView.trailingAnchor.constraint(equalTo: safe.trailingAnchor)
        ])

        buildRecoveryPanel()
        openService()
    }

    private func buildRecoveryPanel() {
        let title = UILabel()
        title.text = "AI-NPC"
        title.font = .preferredFont(forTextStyle: .title2)
        title.accessibilityTraits = .header

        let errorLabel = UILabel()
        errorLabel.text = NSLocalizedString("connection_error", comment: "Displayed on network or TLS failure")
        errorLabel.numberOfLines = 0
        errorLabel.textAlignment = .center
        errorLabel.font = .preferredFont(forTextStyle: .body)
        errorLabel.adjustsFontForContentSizeCategory = true

        let retry = UIButton(type: .system)
        retry.setTitle(NSLocalizedString("retry", comment: "Retry opening the service"), for: .normal)
        retry.heightAnchor.constraint(greaterThanOrEqualToConstant: 44).isActive = true
        retry.addTarget(self, action: #selector(openService), for: .touchUpInside)

        recovery.axis = .vertical
        recovery.spacing = 16
        recovery.alignment = .center
        [title, errorLabel, retry].forEach { recovery.addArrangedSubview($0) }
        recovery.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(recovery)
        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            recovery.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: 24),
            recovery.trailingAnchor.constraint(equalTo: safe.trailingAnchor, constant: -24),
            recovery.centerYAnchor.constraint(equalTo: safe.centerYAnchor),
            errorLabel.widthAnchor.constraint(lessThanOrEqualTo: recovery.widthAnchor)
        ])
    }

    @objc private func openService() {
        recovery.isHidden = true
        webView.isHidden = false
        webView.load(URLRequest(url: ServiceOrigin.url))
    }

    private func showFailure() {
        webView.isHidden = true
        recovery.isHidden = false
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        let allowed = action.targetFrame != nil && ServiceOrigin.allows(action.request.url)
        decisionHandler(allowed ? .allow : .cancel)
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        guard response.isForMainFrame else { decisionHandler(.allow); return }
        guard ServiceOrigin.allows(response.response.url),
              let result = response.response as? HTTPURLResponse, result.statusCode < 400 else {
            decisionHandler(.cancel)
            showFailure()
            return
        }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        if (error as NSError).code != NSURLErrorCancelled { showFailure() }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if (error as NSError).code != NSURLErrorCancelled { showFailure() }
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { showFailure() }
}

