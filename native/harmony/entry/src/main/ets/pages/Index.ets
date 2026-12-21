import { common } from '@kit.AbilityKit';
import { preferences } from '@kit.ArkData';
import { webview } from '@kit.ArkWeb';
import { normalizeServerAddress, isServiceNavigation } from '../security/ServerAddress';

const SETTINGS_NAME: string = 'ai_connect_settings';
const SERVER_KEY: string = 'server_url';
const MIGRATION_KEY: string = 'server_url_v2';
const DEFAULT_SERVER_URL: string = 'https://aic.seami.cloud/';
const LEGACY_SERVER_URL: string = 'https://www.seami.cloud:59900/';

@Entry
@Component
struct Index {
  @State private serverUrl: string = DEFAULT_SERVER_URL;
  @State private initialUrl: string = '';
  @State private draftUrl: string = DEFAULT_SERVER_URL;
  @State private showServerEditor: boolean = false;
  @State private settingsError: string = '';
  @State private pageError: string = '';
  @State private saving: boolean = false;
  private controller: webview.WebviewController = new webview.WebviewController();
  private attached: boolean = false;
  private resetHistory: boolean = false;
  private store?: preferences.Preferences;

  aboutToAppear(): void {
    let address = DEFAULT_SERVER_URL;
    try {
      const context = this.getUIContext().getHostContext() as common.UIAbilityContext;
      this.store = preferences.getPreferencesSync(context, { name: SETTINGS_NAME });
      const saved = this.store.getSync(SERVER_KEY, DEFAULT_SERVER_URL) as string;
      const migrated = this.store.getSync(MIGRATION_KEY, false) as boolean;
      const normalized = normalizeServerAddress(saved || DEFAULT_SERVER_URL);
      address = !migrated && normalized === LEGACY_SERVER_URL ? DEFAULT_SERVER_URL : normalized;
    } catch {
      this.settingsError = '无法读取原服务地址，将使用默认地址。';
    }
    this.serverUrl = address;
    this.draftUrl = address;
    this.initialUrl = address;
  }

  private openServerEditor(): void {
    this.draftUrl = this.serverUrl;
    this.settingsError = '';
    this.showServerEditor = true;
  }

  private async saveServer(): Promise<void> {
    if (this.saving) {
      return;
    }
    let nextAddress: string;
    try {
      nextAddress = normalizeServerAddress(this.draftUrl);
    } catch {
      this.settingsError = '请输入有效的 HTTPS 地址，不要附带 Token 或查询参数。';
      return;
    }
    if (!this.store) {
      this.settingsError = '无法保存设置，请重启 AI-NPC 后再试。';
      return;
    }
    this.settingsError = '';
    this.saving = true;
    try {
      await this.store.put(SERVER_KEY, nextAddress);
      await this.store.put(MIGRATION_KEY, true);
      await this.store.flush();
      this.resetHistory = this.resetHistory || nextAddress !== this.serverUrl;
      this.serverUrl = nextAddress;
      this.showServerEditor = false;
      this.openService();
    } catch {
      this.settingsError = '无法保存服务地址，请重试。';
    } finally {
      this.saving = false;
    }
  }

  private openService(): void {
    this.pageError = '';
    try {
      if (this.attached) {
        this.controller.loadUrl(this.serverUrl);
      } else {
        this.initialUrl = this.serverUrl;
      }
    } catch {
      this.pageError = '无法打开服务，请检查地址后重试。';
    }
  }

  onBackPress(): boolean {
    if (this.showServerEditor) {
      if (!this.saving) {
        this.showServerEditor = false;
      }
      return true;
    }
    if (this.pageError.length === 0 && this.attached) {
      try {
        if (this.controller.accessBackward()) {
          this.controller.backward();
          return true;
        }
      } catch {
        this.pageError = '页面无法返回，请重新连接。';
        return true;
      }
    }
    return false;
  }

  @Builder
  recoveryPanel() {
    Column({ space: 14 }) {
      Image($r('app.media.app_icon')).width(40).height(40)
      Text('AI-NPC')
        .fontSize(22)
        .fontWeight(FontWeight.Bold)
        .fontColor('#15233A')
      if (this.showServerEditor) {
        Text('Server')
          .fontSize(14)
          .fontColor('#45566F')
          .width('100%')
        TextInput({ text: this.draftUrl, placeholder: DEFAULT_SERVER_URL })
          .height(48)
          .fontSize(15)
          .fontColor('#15233A')
          .backgroundColor('#F1F5F9')
          .enterKeyType(EnterKeyType.Go)
          .enabled(!this.saving)
          .onChange((value: string) => {
            this.draftUrl = value;
            this.settingsError = '';
          })
          .onSubmit(() => { void this.saveServer(); })
        if (this.settingsError.length > 0) {
          Text(this.settingsError).fontSize(13).fontColor('#B42318').width('100%')
        }
        Button(this.saving ? '正在保存…' : '保存并连接')
          .width('100%')
          .enabled(!this.saving)
          .onClick(() => { void this.saveServer(); })
        Button('取消', { type: ButtonType.Normal })
          .width('100%')
          .enabled(!this.saving)
          .backgroundColor('#E8EEF6')
          .fontColor('#15233A')
          .onClick(() => { this.showServerEditor = false; })
      } else {
        Text(this.pageError).fontSize(14).fontColor('#B42318').width('100%')
        Text(this.serverUrl).fontSize(13).fontColor('#45566F').width('100%')
        Button('重试').width('100%').onClick(() => { this.openService(); })
        Button('更改 Server', { type: ButtonType.Normal })
          .width('100%')
          .backgroundColor('#E8EEF6')
          .fontColor('#15233A')
          .onClick(() => { this.openServerEditor(); })
      }
    }
    .width('100%')
    .height('100%')
    .padding(24)
    .justifyContent(FlexAlign.Center)
    .backgroundColor('#F8FAFC')
  }

  build() {
    Stack({ alignContent: Alignment.Center }) {
      if (this.initialUrl.length > 0) {
        Web({ src: this.initialUrl, controller: this.controller, incognitoMode: false })
          .width('100%')
          .height('100%')
          .visibility(this.showServerEditor || this.pageError.length > 0 ? Visibility.Hidden : Visibility.Visible)
          .javaScriptAccess(true)
          .domStorageAccess(true)
          .fileAccess(false)
          .mixedMode(MixedMode.None)
          .multiWindowAccess(false)
          .onControllerAttached(() => {
            this.attached = true;
            try {
              webview.WebCookieManager.putAcceptCookieEnabled(true);
            } catch {}
          })
          .onLoadIntercept((event) => {
            return event.data.isMainFrame() &&
              !isServiceNavigation(event.data.getRequestUrl(), this.serverUrl);
          })
          .onPageEnd(() => {
            if (this.resetHistory) {
              try {
                this.controller.clearHistory();
                this.resetHistory = false;
              } catch {}
            }
            webview.WebCookieManager.saveCookieAsync().catch(() => {});
          })
          .onErrorReceive((event) => {
            if (event.request.isMainFrame()) {
              this.pageError = '无法连接 AI-NPC，请检查网络、服务地址和证书。';
            }
          })
          .onHttpErrorReceive((event) => {
            if (event.request.isMainFrame() && event.response.getResponseCode() >= 400) {
              this.pageError = 'AI-NPC 服务暂不可用，请稍后重试。';
            }
          })
          .onRenderExited(() => {
            this.pageError = '页面已关闭，请重新连接。';
          })
      }
      if (this.showServerEditor || this.pageError.length > 0) {
        this.recoveryPanel()
      }
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#F8FAFC')
  }
}

